# K11 Action gateway: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.6 (`t.step` result `blocked` for guardian blocks, tool credentials through `k18.secrets.v1`, ADR-0038; outcome guarantees 2.4, resolution of unresolved executions 4, ADR-0034; feature switch for front bookings, ADR-0028; action type packages 2.3, [ADR-0023](../../decisions/ADR-0023.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k11-action.openapi.yaml`](../../../contracts/k11-action.openapi.yaml), [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml), [`k11-receipt.schema.yaml`](../../../contracts/k11-receipt.schema.yaml), [`k11-events.asyncapi.yaml`](../../../contracts/k11-events.asyncapi.yaml); evidence types `h.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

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

The catalogue [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml) defines per action type: parameter JSON Schema, mode (`read`, `write`, `change` or `delete`, ADR-0022), tool class, which parameters are content (checked by detectors), default token lifetime, and the K16 limit quantities it produces. Each product action type is also a Cedar action in K03's schema (under `execute` or `approve`); installation types come from packages (2.3). Stage 2 starts with `mail.send`, `file.write`, `calendar.write`, `ticket.create`, `payment.create`, `payment.approve`, and the internal `skill.publish` (class A, target K04, used by the K12 publisher) and `workflow.start` (class A, target K07: an agent hands work to people through an admitted workflow, K06 LLD 2.2). A dry run (`POST /v1/rulebook/evaluate`) runs schema, detectors and rulebook without state, token or execution, for K08 test runs and for testing proposed rule document versions.

### 2.1 Tool classes

| Class | What the target can prove | Examples | Autonomy |
|---|---|---|---|
| **A** | Target or its guardian verifies the action token and receipt itself | Own services with K20 integration | up to `unattended` |
| **B** | Target keeps logs that the observer can reconcile (message ID, audit log) | Microsoft Graph mail and files, ticket systems, ERP with audit log | up to `supervised` without guardian, `unattended` with guardian |
| **C** | Nothing reconcilable | Plain SMTP relay, legacy systems | only `assist` or with a guardian proxy (K20) in front |

### 2.2 Normalised parameters and hashes

Parameters are normalised **once**, at declaration, so that K11, K19, K20 and the approver all see the same values:

1. The declaration API validates the parameters against the action type's schema. Every write type has `additionalProperties: false`; unknown fields are rejected, never dropped.
2. It applies the schema defaults and the derived defaults the action type names (e.g. `from` = the principal's mailbox for `mail.send`). Strings are converted to Unicode NFC; numbers must lie in the I-JSON range (RFC 7493).
3. The normalised parameters are stored with the declaration. From then on only they are used: by the rulebook, shown to the approver, hashed and executed.
4. `params` = SHA-256 over the RFC 8785 canonical JSON of the normalised parameters (K19 LLD 1).
5. `content_hash` = SHA-256 over the RFC 8785 canonical JSON of `{"params": <normalised parameters>, "bodies": [<SHA-256 of each content body>]}`. Bodies are the payloads K11 adds and the agent never passes (e.g. attachments fetched from K09), in the order of the action type's `content` list and, within it, array order.
6. Tool adapters build the request only from the normalised parameters, the bodies and fixed constants of the action type; they never add or change a field that carries meaning. They never use batching endpoints (e.g. Microsoft Graph `$batch`): one request per action.

For each action type and protocol, one shared corpus checks that the K11 adapter's request, read back by the K20 translator, yields the same `params` and `content_hash` (K20 LLD 2.1).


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

---

## 3. H2: decision

### 3.1 Order (ADR-0017)

1. **Declaration valid:** schema, target known, tool admitted (K04), purpose in catalogue, booking action types from front sessions only while the switchable feature `front.consumer-booking` is on (ADR-0028); the declaration's `plan_step` names an open step of the agent's signed plan whose action, tool and target equal the declaration (ADR-0020). A retry (`retry_of`) is accepted only for the step's second attempt and only if the first one is `failed`, not `unresolved`.
2. **K03** `Decide` with the action type as Cedar action and the target as resource → deny ends.
3. **K16** `limits/check` with the quantities of the action type → deny ends (reservation kept until execution or withdrawal).
4. **Rulebook:** detectors compute facts; OPA evaluates the active catalogue → `allow`, `deny` or `refer`, with rule IDs and catalogue version.
5. **Approval** on `refer` (3.4).
6. **K19** issue on `allow`.

Each step writes its result; the declaration records the step that ended it. Denials are uniform to the agent (`k11.forbidden.denied`), reasons only in K13 and for the responsible person.

### 3.2 Rulebook

- **Rule documents:** YAML header (id, tier `baseline`/`default`/`exception`, reason code, owner, source, affected action types, data classes, version) plus a Rego module; signed with `k11.rule-document` (K18).
- **Tiers:** an `exception` can only relax a `default`; it never overrides a `baseline` (enforced by the evaluation wrapper, not by rule authors).
- **Result combination:** any baseline deny → deny; else any deny → deny unless an exception for that default applies; else any refer → refer; else allow.
- **Input:** declaration, detector facts, K03 decision summary, principal and agent attributes (pseudonyms, autonomy, risk class), history facts (earlier denied declarations of the same task).
- **Standard rules** from Actarius carried over: payment only for an open invoice; second human above an amount threshold (refer); mail only to the supplier's domain; no IBAN in outgoing mail; no re-declaration of a denied action with changed parameters. Authorisation-like rules moved out (O-02): roles → K03 policies, daily amounts and send limits → K16 limits.
- **Lifecycle** like K03 policy sets: propose with tests, second person approves, shadow, activate after K13 entry.

### 3.3 Signed decision

The rulebook result is signed with `k11.decision` (K18) over declaration ID, parameter hash, result, rule IDs and catalogue version, so K19 can verify it (K19 LLD 3).

### 3.4 Referral

1. The decision is `refer`; K11 notifies eligible approvers (role from the rule, never the principal and never an agent; I-06).
2. The approver sees the declaration (normalised parameters, detector facts, rule) in K01 and confirms or rejects with a justification. The approval is bound to the declaration ID, the parameter hash, action type, target, purpose, principal and agent.
3. The agent must **declare again**; the new declaration runs steps 1–6. The rulebook sees the approval as a fact only if every bound value equals the new declaration's; if anything changed, the approval does not apply.
4. An approval is usable until its `expires` time: default 15 minutes after confirmation, configurable per rule document up to 24 hours. After that it is `expired` and a new referral is needed. An approval is used for at most one token.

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

- The token is consumed only after all other checks have passed (Sigillarch pattern).
- **Step token at call time:** the execute call needs the step token for this plan step (audience `k11`, section 7), which K11 consumes once and records in `t.step`. The action token's lifetime is at most 180 s, and K19 never lets it outlive the delegation, task grant, plan or runtime (K19 LLD 1).
- **User context:** K11 holds the credentials, the agent never does (I-22). For Graph mail, files and calendar in **interactive** runs the adapter obtains the person's user assertion for this plan step from K02 (`/v1/user-assertions`) and performs On-Behalf-Of; in **scheduled** runs (standing orders) it uses its application permission narrowed by Exchange RBAC for Applications or `Sites.Selected`, and only on the signer's own resources. Otherwise the tool's own credentials (owner `k11-adapter-<tool>` in `k18.secrets.v1`, ADR-0038).
- **Receipt** ([`k11-receipt.schema.yaml`](../../../contracts/k11-receipt.schema.yaml)): token ID, target, content hash (canonical parameters plus content bodies), time, gateway instance; signed with `k11.receipt` twice (ES256 **and** ML-DSA-65, K18 LLD 4.11) as a JWS JSON serialization (`SignatureSet`); verifiers require both signatures. Sent with the call to the guardian and target (header `Mycelvion-Receipt`).
- **Unresolved:** if the process fails after consumption and before an acknowledgement, the execution is `unresolved`. K11 never retries it itself and never turns it into `not_executed` by waiting alone. It is resolved by the tool's outcome guarantee (2.4, ADR-0034):
  - `idempotent`: K11 writes `t.step` `unresolved` with `idempotent: true`; the agent may use the step's one retry at once, citing that entry, and K11 sends it with the same idempotency key.
  - `verifiable`: the observer resolves to `done` or `not_executed` (5). Until then K02 and K19 refuse a retry.
  - `unverifiable`: the run's principal or the tool's owner resolves it (`POST /v1/executions/{execution}/resolution`, never an agent) as `done`, `not_executed` or `unknown`, after checking the target.

  Each resolution writes `h.execution` (version 3, `resolved_by`) and a second `t.step` for the same attempt: `done`, `failed` with reason `not_executed`, or `unknown`. After `failed` the agent may use the step's one retry; `unknown` closes the step and the plan without a retry, the agent reports to the person, and K21 opens an incident. A second failure closes the plan (K02 LLD part 2, 5). Every unresolved execution is an event to K21, with run, agent, tool and action type, so that K21 finds who answers for it.
- **Guardian block:** a guardian answers a block with `403` and a problem body that carries the reason code and the token `jti` (K20 LLD 2). The execution becomes `blocked` with `block_reason` and K11 writes `t.step` with result `blocked` (ADR-0038); the token stays consumed and the step is never retried; the K16 reservation is released. K11 trusts the block only when K20's `k20.blocked` event or `h.guardian` entry for that `jti` arrives within the reconciliation window; otherwise the execution is treated as `unresolved`. The step closes the plan; the agent may declare again only under a new plan, and the rulebook sees the earlier block as a history fact.
- **Personal memory filter:** the adapter passes only those K12 entries to a tool call that the declaration referenced and whose scope matches the tool (HLD K11).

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

---

## 7. Security

- Credentials only inside K11 adapters, per tool, from K18; egress allow-list per tool.
- Agents authenticate with their step token (audience `k11`, `stp`) and runtime key (DPoP); the token's `cnf` must match. K11 calls K19, K03, K16 and K02 with its K22 certificate.
- All content checked twice: K11 rulebook and K20 guardian (independent process and keys).
- Detection profile published (what detectors find and what not: paraphrases, images, references are not detected).

---

## 8. Tests

The 75 Actarius attack tests as the baseline suite, extended for K03/K16/K19 integration; every order step failing; declaration outside the signed plan; retry of an unresolved write before H5 for `verifiable` and `unverifiable` tools; immediate retry with the same idempotency key for `idempotent` tools, and the target performs once; log lagging behind the window never gives `not_executed`; resolution by an agent or by a person who is neither principal nor tool owner (refused); `unknown` closes the plan; third attempt; scheduled run on another person's mailbox; parameter change after decision; replay of a consumed token; crash between consume and acknowledgement; referral by the principal (refused); re-declaration with changed parameters; approval expiry and mismatch of each bound value; normalisation (defaults, unknown fields, key order, Unicode forms) gives one hash; adapter and translator agree on the shared corpus; guardian block after consumption, including a forged block answer; observer findings.

---

## 9. Open points

| No. | Point | Proposal |
|---|---|---|
| L11-1 | Exact Actarius code to adopt | Declaration, adjudication, grant consumption and executor packages; review at implementation with origin and commit noted |
| L11-2 | Detectors in K11 and K20 | Two independent implementations (Go here, Rust in K20) tested against one shared corpus (K20 LLD) |
| L11-3 | Approvals in Teams | Adaptive Card via K01's Teams adapter |
