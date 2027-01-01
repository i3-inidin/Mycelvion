# K11 Action gateway: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k11-action.openapi.yaml`](../../../contracts/k11-action.openapi.yaml), [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml), [`k11-rulebook.schema.yaml`](../../../contracts/k11-rulebook.schema.yaml), [`k11-decision.schema.yaml`](../../../contracts/k11-decision.schema.yaml), [`k11-receipt.schema.yaml`](../../../contracts/k11-receipt.schema.yaml), [`k11-tool.openapi.yaml`](../../../contracts/k11-tool.openapi.yaml), [`k11-configuration.schema.yaml`](../../../contracts/k11-configuration.schema.yaml), [`k11-events.asyncapi.yaml`](../../../contracts/k11-events.asyncapi.yaml), [`k11-errors.yaml`](../../../contracts/k11-errors.yaml); evidence types `h.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  AG[Agent runtime K06] -- H1 declare --> D[Declaration API]
  D --> O[Decision orchestrator]
  O --> K03[K03] & K16[K16]
  O --> RB[Rulebook<br/>OPA/Rego + detectors]
  O --> AP[Approvals]
  O -- allow --> K19[K19 issue]
  AG -- H4 execute with token --> X[Executor]
  X --> K19c[K19 consume]
  X --> TA[Tool adapters<br/>MCP, REST, Graph, SMTP]
  TA --> G[K20 guardian] --> T[Target]
  X -->|receipt| K18[K18 sign]
  OB[Observer H5] --> T
  O & X & OB --> K13[K13]
  O & X & OB --> K21[K21 findings]
```

| Building block | Task | Technology |
|---|---|---|
| Declaration API | H1; validates parameters against the action type schema | Go (from Actarius) |
| Decision orchestrator | H2 in fixed order; signs the rulebook decision | Go (from Actarius, extended) |
| Rulebook | Signed rule documents in Rego; evaluated with OPA as a Go library | OPA (Apache-2.0) |
| Detectors | Facts from parameters and content: IBAN (plain, separated, split, Base64, words), recipient domains, attachments, amounts, personal data classes | Go library; K20 has its own independent implementation in Rust, both tested against one corpus |
| Approvals | Referral to a person who is not the principal | Go; notifications via K01 |
| Executor | H4 in fixed order; unresolved handling | Go (from Actarius) |
| Tool adapters | MCP client, REST/OpenAPI, Microsoft Graph (mail, files, calendar), SMTP | Go |
| Observer | H5 reconciliation with target logs | Go, per tool |
| Store | Declarations, decisions, approvals, executions | PostgreSQL |

---

## 2. Action types

The catalogue [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml) defines per action type: parameter JSON Schema, mode (`read`, `write`, `change` or `delete`, ADR-0022), tool class, which parameters are content (checked by detectors), which hold the addresses the action reaches (`recipients`) or an amount (`amount`), which one names a place at the tool and could so name another one than the target (`place`; K20 LLD 5.1), default token lifetime, and the K16 limit quantities it produces: at least one, because K16 counts every action and K19 issues no token without its reservation. Each product action type is also a Cedar action in K03's schema (under `execute` or `approve`); installation types come from packages (2.3). Stage 2 starts with `mail.send`, `file.write`, `calendar.write`, `ticket.create`, `payment.create`, `payment.approve`, and the internal `skill.publish` (class A, target K04, used by the K12 publisher) and `workflow.start` (class A, target K07: an agent hands work to people through an admitted workflow, K06 LLD 2.2). A dry run (`POST /v1/rulebook/evaluate`) runs schema, detectors and rulebook without state, token or execution, for K08 test runs and for testing proposed rule document versions.

### 2.1 Tool classes

| Class | What the target can prove | Examples | Autonomy |
|---|---|---|---|
| **A** | Target or its guardian verifies the action token and receipt itself | Own services with K20 integration | up to `unattended` |
| **B** | Target keeps logs that the observer can reconcile (message ID, audit log) | Microsoft Graph mail and files, ticket systems, ERP with audit log | up to `supervised` without guardian, `unattended` with guardian |
| **C** | Nothing reconcilable | Plain SMTP relay, legacy systems | only `assist` or with a guardian proxy (K20) in front |

### 2.2 Normalised parameters and hashes

Parameters are normalised **once**, at declaration, so that K11, K19, K20 and the approver all see the same values:

1. **Read:** one JSON object as RFC 7493 wants it: no member twice, no half characters. A number is at most 2^53 - 1 in size and keeps its value as a double. Names an agent makes up (`inputs` of `workflow.start`) are in Unicode NFC.
2. **Complete:** texts are converted to NFC. An optional member that is an empty list or an empty text is left out, because a translator cannot tell it from a missing one; if the schema has a default for it, it stays as declared. Then the schema defaults apply to missing members, and the derived defaults the action type names (`derived`; for `mail.send`, `from` = the target of the declaration). A declared value of a derived member has to be the same.
3. **Check:** the result has to match the action type's schema, formats of times and dates included. Every write type has `additionalProperties: false`; unknown fields are rejected, never dropped. The schemas allow each value in one form only, so that nobody can read it differently: addresses without display names, quotes or comments, times in UTC and whole seconds, no control characters in texts that become a header or a name.
4. From then on only the normalised parameters are used: by the rulebook, shown to the approver, hashed and executed. K11 keeps their hash with the declaration. It keeps the parameters themselves only where a person has to see them, encrypted with `k11.data`: with a referral, and with an execution that a person has to resolve.
5. `params` = SHA-256 over the RFC 8785 canonical JSON of the normalised parameters (K19 LLD 1).
6. `content_hash` = SHA-256 over the RFC 8785 canonical JSON of `{"params": <normalised parameters>, "bodies": [<SHA-256 of each content body, as sha256:<hex>>]}`. Bodies are the payloads K11 adds and the agent never passes (e.g. attachments fetched from K09), in the order of the action type's `content` list and, within it, array order.
7. Tool adapters build the request only from the normalised parameters, the bodies and fixed constants of the action type; they never add or change a field that carries meaning. They never use batching endpoints (e.g. Microsoft Graph `$batch`): one request per action.

The cases in [`k11-parameter-corpus.yaml`](../../../contracts/k11-parameter-corpus.yaml) say what comes out; K11 and the translators of K20 both have to pass them. For each action type and protocol, one shared corpus checks that the K11 adapter's request, read back by the K20 translator, yields the same `params` and `content_hash` (K20 LLD 2.1).

### 2.3 Action type packages (ADR-0023)

An installation adds its own action types as a package ([`k11-action-package.schema.yaml`](../../../contracts/k11-action-package.schema.yaml)) in the manifest of a K04 `app` entry. When the entry is admitted, K11 loads the package into its catalogue next to the product types; when the admission ends, the types disappear and open declarations of them are refused.

- A package type is declared like a product type, with its full name (`hr.leave-request`) as `action`. K11 asks K03 with the fixed Cedar action of its mode (`package.write`, `package.change`, `package.delete`) and the type name in the context (`action_type`), so the K03 schema never changes per customer.
- Parameters are normalised and hashed as in 2.2; the package's `additionalProperties: false` is enforced at admission.
- The tool adapter sends only the package's `routes`; the K20 translator for that tool gets the same routes as its allow-list (K20 LLD 2.1). A package cannot add a route to a product type or to another package.
- Namespaces are unique per installation and never equal a product prefix.

### 2.4 Outcome guarantees (ADR-0034)

The tool classes say what the target can prove; the **outcome guarantee** in the tool's K04 manifest (`outcome`) says what K11 may conclude when the target's answer is lost. K04 admits a tool only with a guarantee that its K08 tests show.

| Guarantee | Target gives | Manifest fields | After `unresolved` |
|---|---|---|---|
| `idempotent` | Performs a request with a known idempotency key at most once | `idempotency_header` | Retry allowed at once with the same key; the observer still reconciles |
| `verifiable` | Confirms a request by token `jti` (class A), or a log that carries K11's correlation value and is complete up to a watermark (class B) | `correlation_field`, `log_max_lag_s` | Observer: `done` when confirmed; `not_executed` only when the log is complete past execution time plus `log_max_lag_s` without the correlation value |
| `unverifiable` | Neither (every class C tool; class B without correlation or complete log) | – | Stays `unresolved` until a person resolves it |

- The idempotency key is `<plan>/<step>`, the same for both attempts of a step, so the target deduplicates the retry. The correlation value is the token `jti`, placed in the field the manifest names (e.g. an `X-Mycelvion-Token` mail header or a ticket's external reference).
- A guarantee never widens the autonomy of the tool class (2.1). An `unverifiable` tool in an `unattended` run would leave unresolved steps unseen; K04 admits it only up to `supervised`.

### 2.5 Tools and targets

An agent names a tool, as K04 has admitted it (`<tool>@<version>`), and a target. It never says what a target is: whose it is, in which area, how sensitive. The operator does, in the configuration of K11 ([`k11-configuration.schema.yaml`](../../../contracts/k11-configuration.schema.yaml)), one entry per target:

| Entry | Meaning |
|---|---|
| Name | `<system>:<resource>`, the text a task plan names, e.g. `graph:mailbox/self` or `erp:company-01`. `self` is the principal's own resource |
| Tool | The tool that reaches it; a declaration with another tool is denied |
| Kind, area, data class | The attributes K03 decides with ([K03 LLD](../K03-access-decision/lld.md) 4.1). A target `self` belongs to the area of the call, and its owner is the principal, if that is a person. A service account owns nothing; the rules of its area say what it may do |
| Resource | What the tool calls the target, e.g. the address of a mailbox, in the Unicode form NFC like every text of an action; otherwise K11 does not start. Only the adapter needs it |

A target that is not listed does not exist for K11. The same configuration says over which adapter and through which guardian a tool is reached, and which domains belong to the organisation (which recipients are internal). For now only one tool can have a guardian, and its name is `k20`; K11 does not start with a second such tool or with another name. A guardian stands before one tool, and until each has a subject of its own for its events, K11 cannot tell which of two has reported a block (K20 LLD 5.1). Protocol, endpoint, tool class and outcome guarantee come from the manifest of the admitted version at K04.

K11 uses an admission for as long as K04 says, at most 60 seconds, and forgets it as soon as an event of K04 names the tool. It reads the manifest of a version once and uses it only if it has the hash K04 has admitted.

---

## 3. H2: decision

### 3.1 Order (ADR-0017)

1. **Declaration valid:** schema, target known, tool admitted (K04), offering the action type and usable with the autonomy of the agent (2.1, as the admission says it), its guardian configured exactly when the manifest has one, purpose and data class in the catalogues of K03, booking action types from front sessions only while the switchable feature `front.consumer-booking` is on (ADR-0028); the declaration's `plan_step` names the open step of the agent's signed plan its token was issued for, with the same target (ADR-0020). A second attempt cites the `t.step` entry of the first one (`retry_of`), which has to be `failed`, or `unresolved` on an `idempotent` tool (2.4). After `unresolved` the action type, the tool with its version and the parameters have to be the same, because only then the target takes both for one request: another version can have another guarantee or look for the idempotency key in another place. Otherwise it is refused (`k11.forbidden.step`), and the outcome stays unknown.
2. **K03** `Decide` with the action type as Cedar action and the target as resource → deny ends.
3. **K16** `limits/check` with the quantities of the action type → deny ends (reservation kept until execution or withdrawal).
4. **Rulebook:** detectors compute facts; OPA evaluates the active catalogue → `allow`, `deny` or `refer`, with rule IDs and catalogue version.
5. **Approval** on `refer` (3.4).
6. **K19** issue on `allow`.

After step 4, unless somebody has said no, K11 asks the adapter whether it could send exactly this action (`checkTool`, 4.1). So nobody gets a token, and no person is asked, for something that no request to the tool can hold. It comes that late because the adapter reads the credential of the tool and asks its guardian, and no agent should be able to cause that without the right to the action. Only a dry run (3.6) asks the adapter without K03, and no agent can ask for one.

A halt of the agent, of the action type or of the tool stops a declaration before anything else happens (K14); K19 looks again before it gives the token. K14 halts a tool with all its versions.

The declaration is stored and in K13 before the first question, and the decision before it takes effect. No transaction stays open during a call to another component. The declaration records the step that ended it and what said no there: the rules of K03, the limits of K16 or the rules of the rulebook. The entry `h.decision` also names the entries of K03 and K16 with the answers it rests on (`access`, `limits`), so that in a run with several actions everybody can see which belong together. When K03 says no to K19 after it has said yes to K11, `access` is the entry of that no. A denial at the execution (4) names neither, because only the rulebook is asked again there. The evidence chain names a tool as `<tool>:<version>`, because in its entries `@` stands only before a number or a hash.

**One at a time.** While a declaration of an attempt is being decided, no other one of that attempt begins (`409 k11.conflict.declaration_state`), so an attempt never gets two action tokens. A decision has 30 seconds, or less when the caller's deadline is earlier. Then it ends with `503 k11.unavailable.deadline`, and the attempt is free again. What K11 knows to be in the evidence chain by then, and a token that K19 has given, is still stored: for that K11 has three seconds more, in which nobody else begins. An instance that dies blocks it for no longer either. The same request with the same `Idempotency-Key` gets the stored answer; when the first try had none, it is decided anew.

**Denial or error.** A denial is an answer: `deny`, uniform to the agent, with the step and the reason only in K13 and for the responsible person (table below). It ends the attempt (3.5). An error means that nothing was decided:

| What is wrong | Answer | The attempt |
|---|---|---|
| The parameters do not fit the action type | `422 k11.invalid.parameters`, names the member | stays open |
| The adapter cannot send the action: a parameter does not fit into a request, there is no way for the type and the target, or the tool, its guardian or its credential is not there (4.1) | `422 k11.invalid.parameters`, `501 k11.unavailable.not_built`, `503` | stays open; K11 releases the reservation |
| Not the step of the token, or a second attempt without the right `retry_of` | `403 k11.forbidden.step` | stays open |
| The attempt has ended already | `409 k11.conflict.step_used` | – |
| Unknown action type or target; tool not admitted, without this action type, not the target's, or not for this autonomy; guardian not configured; a ticket whose requester the tool does not learn; a target `self` whose owner the tool does not learn; purpose; data class; feature off | `deny` at `validation` | ends |
| K03, K16 or the rulebook says no | `deny` at that step | ends |
| K03, K16, K19, K13, K14 or K18 halts or is lost | `503`; K11 releases the reservation | stays open; the agent can declare again |
| K19 has given the attempt its token already, e.g. because its answer got lost, or less than 10 seconds are left for the action | `409 k11.conflict.step_used` | gets no token any more; it ends with its step token (3.5), and the second attempt can follow |

**Who learns why.** An agent that knew which step and which rule said no could try its way around them, so its answer never says it. K07 is told, because without it a run fails and nobody knows where and why:

| Who | Learns of a denial or a referral |
|---|---|
| The program of an agent, through K06 or K12, in `declare` and `getDeclaration` | `result` and the reference to the evidence, nothing else |
| K07, in both and in a dry run (3.6) | Also `step`, `rules`, and at `validation` the `reason`. It shows them to the people who answer for the workflow and keeps them out of every agent step |
| K02, K08 and people with `rule.read`, in a dry run | The same as K07. K02 asks before it signs a plan that an agent has filed: it says to the agent only that the plan is refused, and never why (K02 LLD part 2, 4) |
| K06, in a dry run for a test | The same; it goes to whoever runs the test, not into the session of the agent |
| A reviewer with `audit.read` | From `h.decision` at K13: step, reason and rules (K03 LLD 10.1) |
| The person concerned | Nothing from K11. K03 tells them its own reasons, also when their agent was denied (K03 LLD 10.1) |

K11 tells the components apart by the certificate of the caller, not by anything in the request.

A declaration for another step than that of its token is also an event for K21 (`k11.step.refused`, K02 LLD part 2, 4): the agent, or whoever has its token, wants something that the plan does not name. A token that is shown twice is no such event at K11, because `declare` and `execute` both show it (3.5).

### 3.2 Rulebook

- **Rule documents** ([`k11-rulebook.schema.yaml`](../../../contracts/k11-rulebook.schema.yaml)): a header (id, tier, type, title in words, reason code, owner, source, affected action types, data classes) plus a Rego module; signed with `k11.rule-document` (K18). The signature covers id, area, version and the hash of the content, so K20 can check a document it got from K11.
- **Tiers:** `baseline` and `default` are shipped; an area adds documents of the tiers `default` and `exception`, which apply only there. An exception relaxes exactly one condition or referral of the tier `default`; it never overrides a `baseline` (enforced by the evaluation wrapper, not by rule authors). Nothing relaxes a `prohibition`: the executor and the guardians evaluate it again, and they know neither the exception nor whom the action is for.
- **Types** say what a module may define and see:

| Type | Defines | Sees | Evaluated |
|---|---|---|---|
| `prohibition` | `deny` | Only the action: type, mode, target, parameters, facts | At the decision, again before execution on the actual content, and by the guardian (K20 LLD 2) |
| `condition` | `deny` | Everything: also principal, agent, purpose, K03's decision, the record in the target, history | At the decision |
| `referral` | `refer` | Everything | At the decision |
| `exception` | `relax` | Everything | At the decision, only if its default rule denies or refers |

- **Result combination:** any baseline deny → deny; else any deny → deny unless an exception for that default applies; else any refer that no confirmation covers (3.4) → refer; else allow. A rule without a value (undefined in Rego) does not speak. A module that fails or takes longer than 250 ms denies, with an alert, and no exception relaxes that.
- **Facts** come from the detectors as numbers and codes, never as values. History is what the same run declared before and what was denied (and by which step), rejected or blocked. What the target says about the object of the action (`record`, e.g. an open invoice) is read by K11 itself; a caller can never supply it.
- **What detectors find** is in the table below; the cases in [`k11-detector-corpus.yaml`](../../../contracts/k11-detector-corpus.yaml) say it exactly, and K11 and K20 both have to pass them.
- **No way out.** Each document is compiled alone, as package `rule`, with the functions the contract lists (`x-mycelvion-functions`): those that compute with their arguments. The compiler knows no others, so nothing reaches the network, the clock, chance, the environment or the evaluator itself. A module can read only the input, and the time is part of it.
- **No rule that never speaks.** The compiler checks every member of the input a module names against the contract, so `input.facts.ibans.cuont` is refused and not simply never true. Every document has at least one test in which it speaks and one in which it does not. In a prohibition, character classes such as `\w` and `\d` are written out, because the evaluators of K11 and K20 count different letters among them.
- **Shipped rules** are in the table below. Rules about who may do something moved out (O-02): roles → K03 policies, daily amounts and send limits → K16 limits.
- **Lifecycle** like K03 policy sets ([K03 LLD](../K03-access-decision/lld.md) 5.2): propose with tests (`rule.manage`), a second person approves (`rule.approve`), shadow, activate after signature and K13 entry, roll back. The version of the rulebook in an area names the active documents: `<first 16 hex digits of the SHA-256 over id, version and hash of each>`.

**What the product ships.** Each rule is a part of the program with its tests. The program also has the hash of every version there has been, so that a rule cannot change without a new version.

| Rule | Type | Says |
|---|---|---|
| `baseline.text.account-number` | `prohibition` | No account number in a mail or an invitation with a recipient outside the organisation, and none in a ticket, because nobody knows who will read it |
| `baseline.payment.open-invoice` | `condition` | A payment goes only to the creditor of an open invoice, in its currency, and is at most what is still to be paid. What the target cannot show is not paid |
| `default.text.recipient-outside` | `condition` | No mail and no invitation to another organisation. An exception of the area names the domains that are allowed |
| `default.payment.second-person` | `referral` | A second person confirms a payment above 1,000.00, whatever its currency |
| `default.run.tried-again` | `condition` | What a rule, a person or a guardian has refused is not tried again in the same run with other parameters. A limit or a missing right says nothing about the content, so it does not count |

**In an installation.** When K11 starts, it brings the rules of the product into force: each new version is signed once, gets its entry `k11.rule-document` and takes the place of the older one. The unit is not ready before that, and a program that is older than a rule in force does not start, because it would decide by another rule than the guardians. `listRuleDocuments` gives a guardian every rule in force or an error, never a part, since it could not see that a prohibition is missing. A halt stops this operation like every other one. A guardian that has forgotten its rules by the end of the halt reads them again within a minute (K20 LLD 2).

**What detectors find.** The texts of the content are searched as one text: the members the action type lists, in its order, with an end of line between them; below a member in the order of the normal form; where the type leaves an object to the agent, with the names of its members. The text is searched as it is and, if it has markup, also as a reader of the page sees it: without tags and comments, with characters that stand there by name or number. Letters and digits of another shape and digits of other scripts count as plain ones, marks nobody sees as nothing.

| Facts | Found | Not found |
|---|---|---|
| Account numbers | IBAN with the structure of its country and right check digits: plain; with up to 8 marks between two signs; over ends of lines and from the subject into the body; in Base64, also of Base64; in German and English number words | Paraphrases, pictures, references, other encodings and languages, letters of other alphabets that only look alike |
| Recipients | How many, how many of them in the domains of the organisation, and the domains of the others. A subdomain is internal only if it is listed | Forwarding rules and lists behind an address |
| Amounts | A number next to the sign, code or name of a currency, in German, English or Swiss form, also in thousands, millions and billions. If it can be read in two ways, the larger amount counts | Amounts in words, numbers without a currency, currencies that are not listed in the code |
| Personal data | Addresses of mailboxes; telephone numbers with the code of a country, with the zero before the area, or behind a word such as "Tel."; national numbers of Estonia, Lithuania, Germany (tax and pension insurance), Austria and Switzerland by form and check digit; account numbers as above | Names, addresses of houses, descriptions of people, numbers of other countries. A country is added with its cases in the corpus first |

### 3.3 Signed decision

When every step has passed, K11 signs what it decided with `k11.decision` (K18, ML-DSA-65): [`k11-decision.schema.yaml`](../../../contracts/k11-decision.schema.yaml). It names the action, tool, target, mode, parameter hash and lifetime K19 puts into the token, and the decision of K03 and the reservation of K16 it rests on, so none of them can be exchanged. K11 signs no refusal, so a signature always means allow; it is valid for 60 seconds.

### 3.4 Referral

1. The decision is `refer`. The event `k11.referral.changed` tells K01 and K06; the referral waits at most 24 hours.
2. **Who decides:** a person whom K03 lets do so: Cedar action `action.approve` on the target, with the action type in the context (O-02: roles belong to K03, not to the rule). It is never the principal and never an agent (I-06, `baseline.approve.person-only`). K11 also refuses the principal itself.
3. The approver sees the declaration (normalised parameters, detector facts, the rule in words) in K01 and confirms or rejects with a justification. The approval is bound to the parameter hash, action type, tool, target, area, purpose, principal, agent and the rules that referred. One confirmation has to cover every rule that refers, because a token names one approval; so a new referral asks for all of them again. While one waits, the same declaration joins it, and nobody is asked twice.
4. The agent must **declare again**; the new declaration runs steps 1–6. The confirmation covers a referring rule only if every bound value equals the new declaration's; if anything changed, or another rule refers, there is a new referral.
5. A confirmation is usable until its `expires` time: default 15 minutes, configurable per rule document up to 24 hours. After that it is `expired` and a new referral is needed. It is used for at most one token.
6. Whoever has declared can take the declaration back (`withdrawDeclaration`) until it is executed. K11 has K19 revoke the action token first and releases the reservation last, so after the answer nobody can execute it any more. A referral, or a confirmation, that no other declaration waits for ends with it. The attempt of the step goes on, but it gets no second action token.

### 3.5 When an attempt of a step ends

`declare` shows the step token, `execute` consumes it. K11 keeps every attempt it has seen and writes its `t.step` entry once, when it ends:

| End | `t.step` | Then |
|---|---|---|
| Executed | By the outcome (4) | One retry after `failed`, or after `unresolved` on an `idempotent` tool |
| Denied | `refused`, reason `not_executed` | No second attempt: the answer would be the same. Something else needs a new plan |
| The step token expired without an execution, e.g. while a person was deciding | `failed`, reason `token_expired`; for a second attempt see below | The second attempt can use the confirmation. After the end of the task grant the agent needs a new mandate; the confirmation is bound to values, not to a step, so it still counts |

Every two seconds K11 looks for attempts and referrals whose time is over. It ends them first and writes the entry afterwards, so an entry can be late, but it never contradicts what K11 did. A second attempt can begin when the entry of the first one is there, because it has to cite it; the declaration names it as `step_evidence`.

**The second attempt never hides the first (ADR-0034).** It can follow an outcome that nobody knows, at a tool that does the same request only once. For the tool both are one action. So when the second attempt does nothing (the tool refuses it, K11 or a guardian does not send it, or nobody uses it), that says nothing about the action: the first one may have taken place. `failed` or `blocked` would tell whoever reads it that nothing has happened, and a person could order the same again. Therefore such an attempt ends with `unresolved`, in the execution, in both entries and in the event to K21; the reason is still its own, e.g. `target_error`. It gives its room at K16 back, because the first attempt has counted. Only what is known about the first one changes this: when its guardian has said that it sent nothing (4), the second one ends with its own outcome. A later statement of a guardian about the second attempt itself changes nothing, because it is known already that this one did nothing. What becomes of the step then follows 2.4, and no third attempt comes. A second attempt that K11 denies ends with `refused`, as every denial; whoever reports about the step looks at the end of both attempts.

### 3.6 Dry run

`evaluateDeclaration` says what K11 would decide about an action that nobody has declared yet. It does what `declare` does with the declaration, the tool and the rules, and nothing else:

| | Declaration (3.1) | Dry run |
|---|---|---|
| Parameters | Normal form and hash (2.2) | The same, and the answer contains both, because a person has to see what they decide about |
| Validation, detectors, rules, history of the run | Yes | Yes, with the history of the run in which it is asked |
| The adapter: could it send the action (4.1) | Yes | Yes, with parameters. Its error is the answer, as at the declaration: who shows a person an action that cannot be sent asks for nothing |
| K03, K16, a referral, K19 | Yes | No. A `refer` says that a person would be asked, whatever somebody has confirmed before |
| Evidence, database | Yes | Nothing is written |

- **It promises nothing.** Rules, admission and rights can be others when the action is declared; only that decision counts. In a dry run there is no `access`, because K03 is not asked, and no `time` that counts, because the action is declared at another one (3.2). No rule of the product looks at them. A rule of an area can. An empty `unchecked` is therefore no agreement of K03 and K16, whom nobody has asked. And what is refused in the same run after the dry run counts for the declaration (`default.run.tried-again`, 3.2).
- **`deny` holds for every value of what is missing** (`access` and `time` always, the autonomy and the data class if the request does not name them). A rule that can look at something missing is not asked, whatever it would say, and a rule with such an exception does not count. Without the data class the same goes for every rule that is only for some classes, because the declaration can name another one. The answer names in `unchecked` what was missing. So a rule that says no only because something is missing never makes a `deny`, and `allow` or `refer` beside a name in `unchecked` means: allowed or referred, as far as could be seen; the declaration can still be denied for it, or be referred to a person. An example is a rule that allows mails only in office hours: at night the dry run says `allow` with `time` in `unchecked`, and the declaration decides. K07 can therefore end a run on every `deny`, and K02 can refuse a plan. K11 reads from the module what a rule can look at; one that takes the whole input counts as looking at everything.
- **What a decision in a workflow binds to** (K07 LLD 3.1): K07 asks before it shows the task, shows the `parameters` of the answer and binds the decision to `params_hash`, together with type, tool with its version, and target. The later step declares exactly these parameters. Their normal form is that of themselves, so K11 gets the same hash, and a declaration with any other one is not what the person has decided. After `deny` there is nothing to decide about.
- **Without the autonomy.** K07 cannot know how far the agent goes alone before the step has its task grant. K11 needs it in two places: the tool is admitted only up to a level (3.1, step 1), and a rule may look at it (3.2; none of the product does). A dry run without it leaves out the first, does not ask such a rule, and always says so with `autonomy` in `unchecked`. The declaration checks both with the token, and there a missing level is denied. So an action that a person has approved can still be denied with `autonomy_too_high`, and the task has to say that this part is open.
- **No time for a rule.** A rule that does not answer within its 250 ms denies a declaration (3.2). In a dry run that is no `deny`, because it can be the load of the moment, but an error with the name of the rule (`503 k11.unavailable.rule_time`). A rule that fails for another reason denies here too, because it does so every time.
- **Without parameters**, for a plan that does not know them yet, only the validation runs, and `complete` is false. A type that no declaration can pass yet gets the same error here (section 10). After a denial by the validation there is no hash either, but the `reason`.
- **Who asks:** K02, K07 and K08 on their own account (purpose `system.action-check`), with the person and the agent in `on_behalf`; K07 always names an agent, because its steps have one. Every other component needs a token, or it would go around `rule.read`: K06 in a test with the token of the test; a person whom K03 allows `rule.read`, because the answer names the rules. An agent never gets it, since it must not learn who would deny its action (3.1).
- **An agent in a test** (K06 LLD 3.1) has no pseudonym, and the token of the test principal names none. So K06 says in `under_test` for which purpose the agent works and how far it goes alone. K11 decides with both as in a session: the tool has to be admitted for this autonomy, and the rules see this purpose, not the one of the test. A purpose that no agent can have is denied. A rule that looks at the agent is not asked, and the answer names `agent` in `unchecked`. Without `under_test` K11 refuses the request: it would take the agent for a person who acts alone, and a test could pass with an action that every session refuses. Nobody else may send it. What the definition of the agent names, its tools and action types, K06 checks before it asks (K06 LLD 3.1).
- **Halts** stop it like a declaration: those of the type and the tool, and also those of the area and the agent in `on_behalf`. The request does not name the other agents of the chain, so a halt of one of them shows only when the action is declared. With a token K11 knows them all. Whoever gets an error has no preview, and shows none. A dry run has as much time as a decision (3.1), with the question to the adapter in it.

---

## 4. H4: execution

```mermaid
sequenceDiagram
  participant A as Agent
  participant X as K11 executor
  participant K14 as K14
  participant K19 as K19
  participant T as Tool adapter / K20 / target
  participant K13 as K13
  A->>X: execute(declaration, action token, parameters)
  X->>X: verify token signature, cnf = runtime key, exp, epoch
  X->>X: recompute parameter hash = token.params
  X->>X: detectors + rulebook prohibitions on actual content
  X->>K14: halt state (cached stream) and clock check
  X->>K19: consume (atomic)
  X->>K14: halt check again
  X->>T: execute with token and receipt
  T-->>X: acknowledgement (or none)
  X->>K13: h.execution (result, receipt hash)
  X-->>A: result + receipt
```

- The token is consumed only after all other checks have passed (Sigillarch pattern). They are, in this order: the declaration with the step token (same person, agent, run, purpose and step), the action token (its signature, and each claim against the declaration and the key of the runtime), the parameters, the admission of the tool, the prohibitions of the rulebook, the halts, the way to the tool (`checkTool`, 4.1), and the receipt, which K18 has to sign while nothing is used up yet.
- **Step token at call time:** the execute call needs the step token for this plan step (audience `k11`, section 7), which K11 consumes once and records in `t.step`. The action token's lifetime is at most 180 s, and K19 never lets it outlive the delegation, task grant, plan or runtime (K19 LLD 1).
- **User context:** K11 holds the credentials, the agent never does (I-22). For Graph mail, files and calendar in **interactive** runs the adapter obtains the person's user assertion for this plan step from K02 (`/v1/user-assertions`) and performs On-Behalf-Of; in **scheduled** runs (standing orders) it uses its application permission narrowed by Exchange RBAC for Applications or `Sites.Selected`, and only on the signer's own resources. Otherwise the tool's own credentials (owner `k11-adapter-<tool>` in `k18.secrets.v1`, ADR-0038).
- **Receipt** ([`k11-receipt.schema.yaml`](../../../contracts/k11-receipt.schema.yaml)): token ID, target, content hash (canonical parameters plus content bodies), time, gateway instance; signed with `k11.receipt` twice (ES256 **and** ML-DSA-65, K18 LLD 4.11) as a JWS JSON serialization (`SignatureSet`); verifiers require both signatures. Sent with the call to the guardian and target (header `Mycelvion-Receipt`).
- **What stops an execution** has one reaction each:

  | What happens | What K11 does | Answer | End of the attempt |
  |---|---|---|---|
  | A check does not pass, or somebody does not answer | Nothing is stored and nothing used up | The error | None: the agent can ask again |
  | The rules forbid the content by now, e.g. after an update of K11 | The permission is taken back: `h.decision` with `deny`, the token ends at K19, K16 gets its room back | `k11.forbidden.denied` | `refused`, `not_executed` |
  | K19 does not say yes to the use of the token, or its answer is lost | Nothing is sent, and the token ends | `failed` | `failed`, `not_executed` |
  | A halt after the use of the token, or nobody knows the state of the halts any more, also at the adapter or at the guardian | Nothing is sent | `failed` | `failed`, `halted`. Any other error of the class `halted`, e.g. without the keys of K18, is `not_executed` |
  | The adapter answers, or does not | See 4.1 | The state | By the outcome |
  | The database does not take the outcome | K11 tries again for 15 seconds, because only this instance knows the outcome | The state, or the error | By the outcome |
  | K13 does not take the entries | The outcome is stored, and its entries follow | `k11.halted.evidence`; the same request gets the outcome as soon as its entries are there | By the outcome |
  | The instance stops on the way | After two minutes another one asks K19 whether the token was used. If it was not, nobody can use it any more; if it was, or K19 has lost it, nobody knows | – | `failed`, `not_executed`; or `unresolved`, `internal` |

  From the use of the token on K11 goes on by itself: whether its caller still waits, and whether the token of the agent has ended, changes nothing any more.
- **What follows an outcome** is written in the same transaction and sent after it, as often as it takes: the entries `h.execution` and `t.step`, the event about it, and what K16 has to know. An action that took place, or may have, uses its reservation up (`commit`); any other gives it back (`release`). K13, K16 and the event transport do not wait for each other. Only the event about an unresolved execution follows its entry, because K21 cites it. A no of K16 is for the log and is not asked again: the answer would be the same.
- **Unresolved:** if the process fails after consumption and before an acknowledgement, the execution is `unresolved`. K11 never retries it itself and never turns it into `not_executed` by waiting alone. It is resolved by the tool's outcome guarantee (2.4, ADR-0034):
  - `idempotent`: K11 writes `t.step` `unresolved` with `idempotent: true`; the agent may use the step's one retry at once, citing that entry, and K11 sends it with the same idempotency key. The only exception is an answer that the guardian contradicts (see below).
  - `verifiable`: the observer resolves to `done` or `not_executed` (5). Until then K02 and K19 refuse a retry.
  - `unverifiable`: the run's principal or the tool's owner resolves it (`POST /v1/executions/{execution}/resolution`, never an agent) as `done`, `not_executed` or `unknown`, after checking the target.

  Each resolution writes `h.execution` with `resolved_by` (`target`, `observer`, `guardian` or `person`) and a second `t.step` for the same attempt: `done`, `failed` with reason `not_executed`, `blocked` (only from the guardian, see below), or `unknown`. After `failed` the agent may use the step's one retry; `unknown` closes the step and the plan without a retry, the agent reports to the person, and K21 opens an incident. A second failure closes the plan (K02 LLD part 2, 5). Every unresolved execution is an event to K21, with run, agent, tool and action type, so that K21 finds who answers for it.
- **Guardian block:** a guardian answers a block with `403` and a problem body that carries the reason code and the token `jti` (K20 LLD 2). The answer alone proves nothing: the same request may have reached the tool before, for example when a connection broke. The only proof is the event `k20.blocked` with that `jti` and `nothing_sent: true`, from the guardian to which K11 has sent the request (K20 LLD 2.8). Without it the execution is `unresolved`; an event with `false`, an event of another guardian and the entry `h.guardian` change nothing. With it the execution becomes `blocked` with `block_reason` and K11 writes `t.step` with result `blocked` (ADR-0038); the token stays consumed and the step is never retried. The K16 reservation is released if the proof comes before the outcome is stored; after an `unresolved` outcome K16 has counted the action, and keeps doing so. The step closes the plan; the agent may declare again only under a new plan, and the rulebook sees the earlier block as a history fact.
- **When the event comes:** it has a way of its own, so K11 keeps every proof beside the declaration of the token, and event and outcome find each other in whatever order they come. An event is a hint about an execution of K11, never its receipt:

  | Event | What K11 does |
  |---|---|
  | Before the outcome is stored | It waits. When the adapter answers `blocked`, K11 waits up to 5 seconds for it. An answer that was lost, a refusal by the target and a stopped instance become `blocked` with it. What K11 has not sent at all stays `failed` |
  | The target says `done`, the guardian that it has sent nothing | One of them is wrong, so K11 claims neither: before the outcome is stored, the execution becomes `unresolved` with the reason `internal`; a stored `done` stays. Both are an error in the log (L11-4). **No retry follows, whatever the guarantee of the tool:** see below |
  | The target says `failed`, the guardian that it has sent nothing | Nothing has happened, but something has answered in the place of the target: the same error in the log. Before the outcome is stored, the execution becomes `blocked`; a stored `failed` stays |
  | After the outcome `unresolved`, however late | The execution becomes `blocked`, with a second `h.execution` and `t.step` and the event `k11.execution.unresolved` with `resolved_as: blocked`. Entry and event say `resolved_by: guardian` |
  | After the second attempt of the step has begun (`idempotent` tools, 2.4) | It keeps the statement and changes no outcome, because the second attempt decides about the step (L11-5) |
  | After any other outcome, also one that a person or the observer has found | Nothing |
  | Twice | The second one changes nothing. A contradiction is in the log again, because the instance that got the first one may have stopped before it could say so |
  | Lost, or older than the seven days that the transport keeps events | The execution stays `unresolved` and goes the way above |
  | About a token that K11 does not know, for example after its database was restored | Nothing but a warning in the log |

  **A contradiction is a narrower case of ADR-0034.** An `idempotent` tool permits the retry after `unresolved`, because the target does the same request only once. That holds for an answer that was lost. Here the target has confirmed what its guardian has never sent, so somebody may reach the target past the guardian, and a second attempt would end well and hide it. So `t.step` comes without `idempotent`, and K02, K11 and K19 refuse the second attempt. The observer resolves the execution of a `verifiable` tool, a person any other one, as for an `unverifiable` tool. K11 has kept the parameters for them only for an `unverifiable` tool; otherwise they see type, tool, target and hash.

  K11 keeps only a statement whose reason `h.execution` knows, because the entry about the outcome has to name it. Any other one, which can come only from a newer K20, is an error in the log, and the execution stays `unresolved`.

  The event names no epoch and needs none: the ID of a token never comes again, and a guardian that has lost its memory says `false` about the tokens of before (K20 LLD 2.8).
- **The same request again** (same key, same body) gets the outcome of the first one and sends nothing. As long as the first one is at work, it gets `409 k11.conflict.execution_running`.
- **Who sees an execution** (`getExecution`; `getDeclaration` names it, for an agent that has lost the answer):

  | Who | What |
  |---|---|
  | The agent of the declaration, for the same person | The state, the receipt and the entry that proves the outcome. Never `block_reason`, or it could try its way around a guardian. Workflows (K07) get it, because a program reads it there and no model |
  | The person for whom the agent has acted, without an agent | The same with `block_reason`, and while the outcome is unknown the parameters, if K11 has kept them (`unverifiable`, 2.4). `block_reason` beside `unresolved` is a statement of the guardian that came after the second attempt had begun: this attempt has sent nothing, the second one counts |
  | Everybody else | There is none (`k11.invalid.not_found`) |

  While the action is on its way, the state is `unresolved` without an entry and without a receipt, because nobody knows yet whether anything was sent. An outcome whose entries K13 has not taken is no answer either, but `k11.halted.evidence` (I-03).
- **Personal memory filter:** the adapter passes only those K12 entries to a tool call that the declaration referenced and whose scope matches the tool (HLD K11).

### 4.1 Adapters

| Unit | Has | Has not |
|---|---|---|
| `k11-action` (certificate `k11`) | API, decision, rulebook, approvals, executor, PostgreSQL | A credential of a tool, a way out of the installation |
| `k11-adapter-<protocol>` | The credentials (`secret/k11-adapter-<protocol>/<tool>`), the way to the tools of its protocol | A database, a say in what is sent |
| `k11-observer` | The schedule of the reconciliation (5) | A credential, a way out |

As in K10 (LLD 1.1), the unit that decides cannot reach a tool by itself, and the unit that can knows no rules. The gateway calls an adapter over [`k11.tool.v1`](../../../contracts/k11-tool.openapi.yaml) with its certificate and the purpose `system.tool-call`: one decided and consumed action. The adapter keeps nothing, repeats nothing, follows the halts of K14 itself, and connects only to a guardian (with the certificates of the installation) or to hosts on the operator's list.

**What an answer means.** The adapter knows whether anything has left it, the gateway does not. So:

| Answer | Meaning | Execution |
|---|---|---|
| An error (problem), or no connection to the adapter | Nothing was sent | `failed` |
| `done` | The tool has confirmed the action | `done` |
| `failed` | The tool says that it has refused it, e.g. status 4xx, or 5xx before the content was handed over | `failed` |
| `blocked` | A guardian has stopped it | `blocked` with the event that proves it (above), else `unresolved` |
| `unresolved`, an error 500, or no answer at all | Nobody knows. Every status 5xx of a REST tool belongs here, because it can come from a proxy after the tool has acted | `unresolved` |

**Before the token is used** the gateway asks the adapter with `checkTool` whether it could send exactly this action now. The adapter gets the type, the target, the parameters and the declared version of the tool, but neither token nor receipt. So an action is refused before a token is used up if

- the adapter has no way for its type and target, or the guardian is configured for another version of the tool (`501 k11.unavailable.not_built`);
- a parameter cannot be written into the request (`422 k11.invalid.parameters`);
- tool, guardian or credential is not there (`503`).

The same action can then be executed later, as long as its action token lasts. Other parameters cannot be declared in this attempt, because it has its action token already (`409 k11.conflict.step_used`, 3.1), and withdrawing the declaration does not change that. So the gateway asks the same at the declaration, before the attempt gets its token (3.1), and in a dry run (3.6). At the execution only what has changed since then can still refuse the action.

`performAction` checks the same again, because something can change in between. By then the token is used up: the same error makes the execution `failed`, and it stands only in the log.

**What leaves the installation.** Action token and receipt name people and agents by pseudonym. The gateway hands them to the adapter only when a guardian or a tool of class A checks them. Any other tool gets the correlation value and nothing else of ours; a mail would carry the rest to its recipients.

**REST** (`k11-adapter-rest`): the adapter has no routes of its own. Before every check and every action it asks the guardian which requests it takes ([`k20.routes.v1`](../../../contracts/k20-routes.schema.yaml), K20 LLD 2.3), so there is one place where they are written down. For a tool without a guardian it answers `not_built` before it asks anybody, because a tool must not say itself what it may get. It sends nothing unless

- the guardian is that of the same tool and knows the declared version, and its headers for the idempotency key and the correlation are those of the manifest;
- exactly one route is for this action type and target;
- every parameter in the path has one spelling only: a whole number, or a text without a slash, a backslash, a percent sign, a semicolon, a question mark, a number sign and control characters;
- the parameter that the route calls its `place` is, letter by letter, what the tool calls the target; one that the route calls `place_inside` names something inside the target and is not compared (K20 LLD 5.1);
- the body has no more than 1 MiB;
- at least two seconds are left for the action (`unavailable.deadline`), because later nobody would learn what became of it.

It looks for halts of the tool, of the action type and of the action token before it asks the guardian, as the gateway has done before; the guardian looks again directly before the tool. All three name the tool by its ID in K04, without the version.

Every other parameter is a member of the JSON object in the body; `DELETE` has no body and takes no further ones. The credential in K18 is the whole value of its header. Each request goes out once, over a connection of its own, and no redirection is followed. What an answer means depends on the header `Mycelvion-Guardian`:

| Answer | Outcome |
|---|---|
| `forwarded` with 2xx, except 202 and 207 | `done` |
| `forwarded` with 408, and with 409 when the tool takes an idempotency key | `unresolved`: 408 does not say how far the tool has come, and the second attempt has the key of the first one (2.4), so 409 can mean that the first one is still at work |
| `forwarded` with any other 4xx | `failed`. After 401 the credential is read again from K18 |
| `forwarded` with anything else | `unresolved` |
| `stopped` with a block that names this action token | `blocked` |
| `stopped` for another reason, e.g. a halt, a tool that is down, or a token the guardian cannot read | An error: nothing was sent |
| `unanswered`, no such header, an answer that breaks its contract, or no answer | `unresolved` |

**SMTP** (`mail.send`): TLS from the first byte (RFC 8314). One message with one transaction: when the server refuses one recipient, the adapter ends the transaction, and nobody gets the mail. The two headers are longer than a line may be, so they are folded after every 76 characters, and the reader removes all white space from their values. A guardian answers a block, which HTTP answers with `403` and a problem, with the status `554 5.7.1` and the text `mycelvion-block <reason> <token jti>`. The message ID is `<<token jti>@<domain of the sender>>`; it is the `target_ref` of the execution.

---

## 5. H5: observer

Per tool, the observer reads the target's log (Graph message trace or sent items, ticket audit log, ERP audit log) every 5–15 minutes and matches each target action with a receipt:

| Finding | Meaning | Action |
|---|---|---|
| Target action without receipt | Something acted outside the crossing | K21 incident (severity: K21 LLD 1) |
| Receipt without target action | `verifiable`: `not_executed` once the log is complete past execution time plus `log_max_lag_s`; otherwise not yet decided | Resolve unresolved per 2.4; K21 if repeated |
| Content hash mismatch | Content changed after the gateway | K21 incident (severity: K21 LLD 1) |
| Receipt of a `blocked` execution, no target action | Expected: the guardian stopped it | None; counted for K15 |
| Target action for a `blocked` execution | Guardian bypassed, or a forged block answer | K21 incident (`action_after_block`; severity: K21 LLD 1) |

The outcome signals feed K12 (L2) as `target_reconciliation`.

---

## 6. Operations and failure cases

| Item | Value |
|---|---|
| Instances | ≥ 2 for API and executor; observer leader-elected |
| Decision latency | p95 ≤ 300 ms (without approval) |
| Dependency failure (K03, K16, K19, K13, K14, K18) | Halt, never deny or allow |
| Target down | Execution fails before consumption if detected by health check; after consumption → unresolved |
| Rulebook evaluation error | Deny and K15 alert |

### 6.1 Errors

The shared reasons (ADR-0042) and those of [`k11-errors.yaml`](../../../contracts/k11-errors.yaml), which say what to check first. A denial, a block and a lost answer are states, not errors: whoever asked gets the declaration or the execution with its state.

### 6.2 What K11 keeps

K11 has a database of its own. People and agents are in it as pseudonyms, and what they have written is encrypted with `k11.data` (K18).

| What | In the clear | Encrypted |
|---|---|---|
| Attempt of a plan step | Its step token by ID, when that ends, how the attempt has ended | – |
| Declaration | What was declared with the hash of the parameters, the decision, the reservation of K16 | The action token, so that the same request gets the same answer |
| Referral | What a confirmation is bound to, the rules that ask for it | Parameters and facts, for the person who decides |
| Execution | When it began, the hash of what was sent, its receipt, the outcome with the ID and the status that the tool gave | The parameters, only as long as a person may have to find out what became of the action (`unverifiable` tools, 4) |
| Statement of a guardian that it has sent nothing (4) | The declaration, the guardian and the reason | – |
| Version of a rule document | What it says, its tests, its state, both signatures and the entry about it | – |

The ID that a tool gave can hold an address, and it stands in the clear all the same: the outcome of an action has to be stored also when K18 does not answer.

K11 locks the attempts of a plan step while the rules of 3.1 and 3.5 decide about them, so two instances never give the same attempt away. Events wait in the same database and are sent after their change (`k11.referral.changed`, `k11.content.rejected`, `k11.execution.done`, `k11.execution.unresolved`), and so do the entries about what ends without a call (3.5), about outcomes (4) and about rules that come into force (3.2), and what K16 has to know of the outcomes.

Everything about actions stays for 30 days, so that people and workflows can look at what came of one. Then K11 deletes it, except an attempt whose outcome nobody knows yet. The evidence chain keeps what has happened. Every version of a rule stays, because the evidence names the rules by their versions.

---

## 7. Security

- Credentials only inside K11 adapters, per tool, from K18; egress allow-list per tool.
- Agents authenticate with their step token (audience `k11`, `stp`) and runtime key (DPoP); the token's `cnf` must match. K11 calls K19, K03, K16 and K02 with its K22 certificate.
- All content checked twice: K11 rulebook and K20 guardian (independent process and keys).
- Detection profile published: what detectors find and what not (3.2).

---

## 8. Tests

The 75 Actarius attack tests as the baseline suite, extended for K03/K16/K19 integration; every order step failing; declaration outside the signed plan; retry of an unresolved write before H5 for `verifiable` and `unverifiable` tools; immediate retry with the same idempotency key for `idempotent` tools, and the target performs once; a second attempt that is refused (401, 403, 429, 5xx) or not sent after an `unresolved` first one never makes the step `failed` (3.5); log lagging behind the window never gives `not_executed`; resolution by an agent or by a person who is neither principal nor tool owner (refused); `unknown` closes the plan; third attempt; scheduled run on another person's mailbox; parameter change after decision; replay of a consumed token; crash between consume and acknowledgement; referral by the principal (refused); re-declaration with changed parameters; approval expiry and mismatch of each bound value; normalisation (defaults, unknown fields, key order, Unicode forms) gives one hash; adapter and translator agree on the shared corpus; guardian block after consumption, including a forged block answer; observer findings.

---

## 9. Open points

| No. | Point | Proposal |
|---|---|---|
| L11-1 | Exact Actarius code to adopt | Declaration, adjudication, grant consumption and executor packages; review at implementation with origin and commit noted |
| L11-2 | Detectors in K11 and K20 | Two independent implementations (Go here, Rust in K20) tested against one shared corpus (K20 LLD) |
| L11-3 | Approvals in Teams | Adaptive Card via K01's Teams adapter |
| L11-4 | A target reports success and its guardian that it has sent nothing (4). Only the log says so when the outcome was stored before. When the event came first, the log can miss it, if the instance stops right after it has stored the outcome; the execution then still waits for somebody as `unresolved` | An incident at K21 of its own type; the one for a target action after a block (5) comes from the observer only |
| L11-5 | The proof of a block comes after the second attempt of an `idempotent` tool has begun (4) | The first execution stays `unresolved`, and nothing is sent again because of it. K11 keeps the statement, and `getExecution` shows its reason to the person. The operation with which they resolve the execution has to take it into account |
| L11-8 | Nobody compares the data class of what goes into an action with the purpose. K11 sends K03 the higher class of content and target, but the baseline looks only at that of the target, so restricted content can go to a confidential target under a purpose that is not for restricted data. K11 also takes the class of the target when the declaration names none, K06 lets a session declare less than it has read, and an `action` step of a workflow has no class (K07) | A rule in the baseline that refuses a class which the purpose does not have, as for models. Before it: the class is required in the declaration, K06 refuses a writing step whose class is below the highest that the session has read, and K07 takes the highest class of what the parameters read |
| L11-9 | Which crossing an agent uses to look something up with a tool, e.g. one of an MCP server, is open. I-02, the K09 HLD (3 and 6) and K07-D5 give all reading to K09; ADR-0014 (W-5) and the K19 LLD (L19-2) have an action token with a frame for reads, and W-5 names no crossing | The owner decides, with an ADR either way; nobody builds a part of it before. Recommended: K09, because I-02 then needs no exception, and reading has an account of its own at the tool that can only read, which a person confirms at the admission. At first only operations with the same answer for everybody in the area, because neither crossing can ask a tool over MCP or REST as the person of an agent today (K02 LLD 5.4) |

---

## 10. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| Operations (3 to 5) | A declaration can be made, read and withdrawn (3.1 to 3.5), an allowed action can be executed and its outcome read (4), and rule documents can be read (3.2). Every other operation answers `not_built`: the decision about a referral, the resolution of an execution by a person, and the lifecycle of rules. A dry run (3.6) with another version of a rule document answers `not_built` too | Built part by part, the decision before what follows it |
| The rules of an area (3.2) | Only the shipped rules are in force, in every area, and K11 itself takes them from its program. Nothing waits for a person yet: the only one of them that refers is about payments, and those are denied for now | Nobody can propose a rule yet, so the program and the database have the same ones |
| The people who answer for a tool see its executions (4, contract `k11.action.v1`) | Only the principal and the agent of the declaration do | Who answers for a tool stands in K04, and K11 does not read it yet. It comes with the resolution by a person, who needs it |
| The filter for personal memory (4) | A declaration that names entries of the memory is refused with `not_built` | It comes with the execution; until then K11 does not take what it would not check |
| Attachments, inputs of `workflow.start` (2, 3.1) | Their declaration and their dry run are refused with `not_built`, for `workflow.start` also a dry run without parameters | K11 cannot fetch a content from K09 or read the definition of a workflow yet, and it never decides about something it has not seen |
| Every ticket has the principal as its requester (2, K03 LLD 3.2) | Every `ticket.create` is denied with the reason `requester_unknown`, in a dry run, at the declaration and again before the execution | K11 knows people by pseudonym only and cannot tell a ticket system yet who the requester is. K03 lets everybody open a ticket only because it is in their own name, so K11 sends none without it |
| A target `self` is the principal's own (2.5, K03 LLD 3.2) | Every action on such a target is denied with the reason `owner_unknown`, in a dry run, at the declaration and again before the execution. `k11-adapter-rest` answers `not_built` for each of them | K11 knows the tool and the kind of the target, but not whose it is, and the call to an adapter (`k11.tool.v1`) has no field for the person. K03 allows these actions because owner and principal are the same person, so an adapter that guesses could write into somebody else's mailbox. It ends for each adapter that learns the person |
| The correlation value stands in the field that the manifest names (2.4) | `k11-adapter-rest` puts it into a header only, and only when the guardian names the same header. A tool that keeps it in a member of the body, e.g. a ticket's external reference, gets `not_built` | `k20.routes.v1` names a header, and a member that the guardian does not know would be blocked |
| The feature `front.consumer-booking` (3.1) | Not asked | There is no booking action type yet |
| `record` in the input of the rules (3.2) | Always missing, so every payment is denied | It comes with the first adapter that can read the target |
| Building blocks "from Actarius" (1, L11-1) | Written anew; ideas and test cases of Actarius only | The contracts, the order of the steps and the outcome guarantees differ, and adopted code would need its origin noted (ADR-0016) |
| K21 hears of a declaration for another step (3.1) | Only `system.refused` says it | The event is newer than this part of the code |
| Adapters (4.1) | Only `k11-adapter-rest` is built. It reaches tools only through a guardian, takes no attachments, and names no `target_ref`. An action of another protocol, e.g. `mail.send`, can be declared, but its execution ends with `unavailable.target` before a token is used | A tool without a guardian and one of class A follow later; what the answer of a tool calls the new object is different for each tool and needs a place in its manifest |
| Action type packages (2.3) | Not loaded | They come with the packages of K04 |
