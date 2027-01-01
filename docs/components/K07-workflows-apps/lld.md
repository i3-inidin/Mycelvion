# K07 Workflows and standard apps: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k07-workflow.openapi.yaml`](../../../contracts/k07-workflow.openapi.yaml) with [`k07-workflow.schemas.yaml`](../../../contracts/k07-workflow.schemas.yaml), [`k07-definition.schema.yaml`](../../../contracts/k07-definition.schema.yaml), [`k07-errors.yaml`](../../../contracts/k07-errors.yaml), [`k07-events.asyncapi.yaml`](../../../contracts/k07-events.asyncapi.yaml); evidence types `k07.run`, `k07.hook`, `k07.campaign` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  T[Triggers: K06 schedule/event,<br/>inbound hooks, K01 start] --> API[Workflow API]
  API --> TS[Temporal service<br/>PostgreSQL]
  TS --> W[Workers, Go<br/>generic interpreter]
  W --> K06[K06 agent step]
  W --> K11[K11 action step]
  W --> INB[Task inbox<br/>K01 web, Teams]
  W --> K13[K13 evidence]
  H[Hook intake] --> API
```

| Block | Task |
|---|---|
| Workflow API | Definitions (registered in K04 as kind `workflow`), runs, tasks, hooks |
| Temporal service | Durable state, timers, signals; PostgreSQL persistence; not reachable from outside K07 |
| Workers | One generic workflow type interprets the admitted definition version; one activity per step kind. As built, and proposed: 9 |
| Task inbox | Person tasks; K01 shows them in the web app and as Teams adaptive cards |
| Hook intake | Inbound app events: signature or mTLS check, schema, de-duplication by event id, then trigger matching |

---

## 2. Definition

A definition is YAML that validates against [`k07-definition.schema.yaml`](../../../contracts/k07-definition.schema.yaml). Example:

```yaml
name: invoice-intake
version: 1.2.0
purpose: act-on-behalf
inputs_data_class: internal
inputs:
  invoice: { type: string, pattern: "^INV-[0-9]+$", title: Invoice }
schemas:
  invoice:
    type: object
    required: [creditor, amount_cents, currency]
    properties:
      creditor: { type: string, pattern: "^CR-[0-9]{6}$" }
      amount_cents: { type: integer, minimum: 1 }
      currency: { type: string, enum: [EUR, USD] }
steps:
  - id: extract
    kind: agent
    agent: a-7k2m9x4q8w1e6r5t3y0u2i7o9p
    scopes: ["read:knowledge"]
    data_class: confidential
    input: "'Read the invoice ' + inputs.invoice"
    extraction_schema: { $ref: "#/schemas/invoice" }   # structured extraction (K06 LLD 4.1)
  - id: small
    kind: condition
    when: "steps.extract.output.amount_cents <= 500000"
    then: create
    else: check
  - id: check
    kind: task
    title: Approve an invoice of more than 5,000
    assignee: { group: accounts-payable }
    preview: create
    outcomes: [approve, reject]
    timeout: P2D
    decision: { binds_to: [preview], four_eyes: true, reason_required: true }
  - id: approved
    kind: condition
    when: "steps.check.outcome == 'approve'"
    then: create
    else: end
  - id: create
    kind: action
    agent: a-7k2m9x4q8w1e6r5t3y0u2i7o9p
    scopes: ["write:target/payment"]
    data_class: confidential
    action_type: payment.create
    tool: erp-payments
    target: erp:company-01
    params: "{'invoice': inputs.invoice, 'creditor': steps.extract.output.creditor, 'amount_cents': steps.extract.output.amount_cents, 'currency': steps.extract.output.currency}"
```

After a step the run goes on with the step below, or with the one that `next` names. A `condition` goes on with `then` or `else`; a `task` or a `wait` whose time is over with `else`, and without it the run fails. Each of them names a later step or `end`, so every run comes to its end.

| Step kind | Effect |
|---|---|
| `agent` | Starts a K06 session in mode `workflow`; output is the session's answer, or a structured object if `extraction_schema` is set. The step names the agent to which the person has delegated, and the scopes it needs |
| `action` | Declares a K11 action on behalf of the run's person; K11 decides, asks for approval if the rulebook requires it, issues the token and executes. It names an agent and scopes as well, because only agents have delegations |
| `task` | A person task (input form or decision) for a person or group in the area; completes on submit or times out. `shows` names what the person sees for it: the inputs of the run, outputs of earlier steps |
| `condition` | CEL expression on inputs and step outputs; chooses the next step |
| `wait` | Timer (ISO 8601 duration) or an event of an app with a CEL filter, then with a `timeout` |
| `notify` | Message to people through K01; text from a template of the definition, never from untrusted output |
| `campaign` | Company-wide message to every member of a group, with optional per-member confirmation, reminders and aggregated progress (5.1) |

Limits: at most 50 steps, no loops, run duration ≤ 90 days. An `agent` or `action` step may ask for one second attempt after a failed one (`retry: 1`), as far as ADR-0034 allows it.

### 2.1 Checks

`registerDefinition` takes the YAML, checks it, registers it as a version in K04 and asks for its admission. K04 also takes manifests of workflows from others and knows only the schema. Therefore K07 checks every version again when it loads it for the first time, and starts nothing with one that does not pass.

| What | Rule |
|---|---|
| Text | One YAML document with nothing but maps, lists, texts, numbers and booleans: no anchors, tags or names that occur twice. K04 keeps it as canonical JSON (RFC 8785); its hash is that of the manifest |
| Schema | `k07.definition.v1`; a member that it does not know is refused |
| Order | IDs of steps are unique, every `next`, `then` and `else` names a later step or `end`, and every step can be reached. A task with `else` has a `timeout` |
| Names | Schemas, forms and templates exist, and the places in a template have a value each, in every language the same. An object requires only members that it has |
| Values | In an input, a schema or a form, every value of a list has the type of its field. A format, a pattern and a greatest length are only for texts, a minimum and a maximum only for numbers, and the minimum is not above the maximum |
| Expressions | They compile, give what the step needs (a truth value, a text, a map) and read only what is declared. What a run may have gone past is read only by an expression that asks `has(…)` first |
| Texts | Only the input of an agent reads free text (4). A condition, a filter, a message or a parameter of an action that reads it is refused |
| Tasks | `shows` names inputs or earlier steps that have an output. What a decision binds is shown: inputs or outputs through `shows`, the action through `preview`. The parameters of that later action read only what is there when the task is created. A decision with four eyes is not for the person of the run |
| Time | Every duration is between a second and 90 days. Reminders of a campaign need a deadline, and each comes before it (5.1) |
| Data class (proposed, 8.1) | Every step with an agent, and the record of a campaign, names one; the inputs and each form can name one, and otherwise have that of content without a label. K03 has it in the installation, and the purpose of the definition allows it. That of a step is not below that of anything it reads: the inputs, a form that somebody has filled in, the output of an agent |
| Purpose | K03 knows it in the installation, and it is for actions (path H). Confirmations of a campaign are recorded elsewhere (`record_to`) only for `compliance-attestation` (5.1) |
| Trigger | A definition for hand-overs has no inputs of its own and only waits and tasks for groups (3.2) |

A definition that fails is refused with the places that are wrong (`k07.invalid.definition`): first those that JSON does not have, then the first ones that the schema refuses, then those of order, names, values, times and campaigns, those of expressions and tasks, because the order says what an expression can read, and at last those of the purpose and the data classes, which K03 has.

**Into K04.** Entry, version and request for admission are three changes in K04, each with the rights of the caller and with their Idempotency-Key; K07 keeps nothing of them. The first version of a name makes the entry, of which the caller is owner and responsible person, in the risk class they give. A retired entry does not count, so its name can begin anew. An attempt that has stopped in between goes on when the same definition comes again, whatever its key: a version that K04 has with the same hash is taken for registered, and nobody asks twice for an admission. K04 takes workflows only when the operator has switched on the kind (`MYCELVION_K04_KINDS`).

---

## 3. Whose run

- **Starting** needs the right `workflow.start` on the definition (K03; target of kind `workflow` with the owner of the entry in K04). By default only the owner has it; an area gives it to others with a rule, e.g. to a group. The ID of the target is `workflow:<name>`, as in the declaration of an agent (K11 LLD 2.5), its data class `internal`. The question names a class as well: `internal` for the list of what somebody is offered, because nothing is handed over there; for a real start the higher one of `internal` and the class of the inputs (8.1, proposed).
- **What somebody is offered** (`listDefinitions`): the active entries of their area, of which K03 lets them start some, and of these the admitted versions. Whoever may start a workflow need not be able to read its entry, so K07 asks K04 on its own account. A definition for hand-overs is not offered, because only its event starts it (3.2). An admitted version that fails the checks (2.1) is not offered either, and the log names entry, version and places. Definitions stay in memory by their hash; what is admitted is asked anew each time.
- A run belongs to exactly one person: the starter in K01, or the owner of the trigger. Trigger-started runs need that person's standing delegation for the workflow's agents and action types and a standing order the person signed for the workflow's trigger. **Each step is a mandate** (`workflow_step`, ADR-0020): K07 asks K02 for the task grant of that step (≤ 1 h), declaring the scopes the step definition names; the agent or K07 files the step's task plan and obtains single-use step tokens; K07 closes the grant when the step completes.
- Action steps run under the step's signed plan; where K07 itself calls a crossing, it does so as intermediary (outer `act`, K02 5.4) with the step token, and K03 sees the run's person as principal.
- A `task` for another person is that person's own decision in their own session; it is not a delegation. If it approves a K11 action, it is a K11 approval (`approve` in K03).
- A task for a group is for everybody whom K03 lets complete it (`task.complete` on the group, by default its members). The first one who completes it has done it for all. No agent completes a task, whoever it acts for (K03 baseline).
- Every start path (K01 start, "run now", K06 trigger, inbound hook, and an agent session declaring the K11 action type `workflow.start`, K06 LLD 2.2) passes the same checks: definition admitted (K04), no K14 halt in scope, valid delegation. Each `action` step is checked again by K03 and K11 when it runs, not only when the run started.

### 3.1 Decision tasks (ADR-0019)

A `task` step may contain a `decision` block ([`k07-definition.schema.yaml`](../../../contracts/k07-definition.schema.yaml)):

```yaml
  - id: approve_payment
    kind: task
    title: Approve a payment
    assignee: { group: accounts-payable }
    shows: [inputs, extract]
    preview: create
    form: { $ref: "#/forms/review" }
    outcomes: [approve, reject]
    timeout: P2D
    decision:
      binds_to: [definition, inputs, outputs, preview]
      four_eyes: true
      reason_required: true
```

- **Binding:** when the task is created, K07 computes a hash over the parts named in `binds_to`. `outputs` covers the outputs of earlier steps that the task shows. `preview` covers the action of a later step as K11 has answered about it. The hash is stored with the task and given out only together with the content (`getTask`), so nobody decides without having it in front of them; completion is refused with `k07.conflict.binding_changed` if the hash no longer matches. A step after the task uses the bound values, never values evaluated again later.
- **What the hash is over** (proposed, L07-4): SHA-256 over the canonical JSON (RFC 8785), as K02 does it for a task plan and K11 for parameters, of one object (`Bound` in [`k07-workflow.schemas.yaml`](../../../contracts/k07-workflow.schemas.yaml)). It has the name of its form, the run, the step and exactly the parts that `binds_to` names: the hash of the manifest, the inputs, the outputs, and of the preview the action type, the tool, the target and the `params_hash` that K11 gives. A part that is named and not there is an error, never left out.
- **The preview comes from K11** (K11 LLD 3.6). A definition names a tool without a version, so K07 first asks K04 which one is admitted in the area (`checkAdmission`). Then it asks K11 for a dry run (`evaluateDeclaration`), on its own account (purpose `system.action-check`), in the run, and with the data class of the later step, and with the run's person, area and purpose and the agent of that step in `on_behalf`. The task shows the tool with its version and the `parameters` of the answer, not those that K07 has worked out. The later step declares exactly these. If that version is not admitted any more, K11 denies the action; K07 never takes another one. An error or an answer without a hash is no preview, and without it there is no decision. After `deny` there is nothing to decide about: nobody gets the task, and the run fails (`k07.forbidden.action_denied`). Who learns what K11 has answered is in 6.1. After `refer` the task shows that K11 will ask a person as well; what K11 would decide is no part of the binding. A preview is no permission: K11 decides when the action is declared, and can then ask a person again.
- **What K11 could not check** (K11 LLD 3.6). K11 names it in `unchecked`: `autonomy`, because how far the agent goes alone is not known before the step has its task grant; `access`, because a dry run does not ask K03; and `time`, because the action is declared at another one. K07 names the data class of the later step (8.1), so a fourth gap, `data_class`, does not come up. Apart from the autonomy, a name is there only if a rule about this action depends on it. The preview keeps the names, and K01 says beside it that this could not be checked yet, and that after the decision the action can still be denied for it or referred to a person. Like the result it is no part of the binding.
- **A gap ends no run.** K11 does not ask a rule that looks at something missing, so its `deny` holds for every value, and K07 ends the run on every `deny` and on nothing else that K11 answers here. An action that a rule permits only in office hours has a preview at night, with `time` in `unchecked`. A rule that does not answer in time is an error (`503 k11.unavailable.rule_time`): no denial and, like every other error, no preview. K07 always gives the parameters, because a definition whose task does not know them yet is refused (2.1). An answer that is not `complete` without a denial, or that names something unknown, is therefore a fault and no preview.
- **Whole:** what is bound is what `getTask` gives, unshortened. Where a page shows less, it says so and leads to the rest. A step that the task shows and that the run has gone past is named as absent, also in the hash.
- **Frozen selection:** if the next action works on a set of objects (e.g. a query), the set is resolved into ids before the task is created and is part of the preview. Objects that appear later are not covered.
- **Four eyes:** with `four_eyes: true`, the run's person and every person who completed an earlier decision task of the same run cannot complete the task (`k07.forbidden.four_eyes`).
- **Reason:** with `reason_required: true`, completion needs a `reason` (≤ 2,000 characters). K07 stores the reason with the task; `k07.run` records its hash and the binding hash.
- **Order of the checks:** four eyes, whether the task is still open and its time not over, the binding, the outcome, the reason, the form. The first one that fails is the answer, and the task stays as it is. A task whose decision has to bind something and that has no binding is a fault of K07, never a decision without one; so is a binding of a task that binds nothing.
- **Expiry:** an undecided task ends at `timeout` as `timed_out`; the run takes the `else` path or fails (`k07.conflict.time_over`). It never counts as approved.

### 3.2 Hand-over hooks from K01 front (ADR-0027, ADR-0029)

Front conversations (chat, mail, form, agent endpoint, calls) are handed to people by K01, not by the front agent (K01 LLD part 2, 4 step 6). K01 posts event `k01.handover` ([`k01-events.asyncapi.yaml`](../../../contracts/k01-events.asyncapi.yaml)) to the hook intake `/v1/hooks/k01-front` over mTLS with the `k01-front` or `k01-voice` certificate; no other sender is accepted for this event type. Each front agent has one admitted hand-over definition; it names the event and the handle of the front (`trigger: { event: k01.handover, front: support }`); what ties the two together is open (8, L07-3).

- The definition may contain only `task` steps for groups of the service account's user list, and `wait` steps. Such a run acts for nobody: it shows a case to people. It therefore needs no standing delegation and no standing order, and belongs to the service account's owner (accountable, ADR-0025). K07 refuses to bind the trigger `k01.handover` to a definition with an `agent` or `action` step.
- Inputs: the definition names none, they are the event's data (conversation, channel, front, level, bound reference, reason, agent note with flag `untrusted_input`, contact for the answer, and for calls the hand-over kind and the transcript reference with consent only).
- What the person then does (answer the customer, change a contract) runs in their own session under their own rights.
- Hooks are de-duplicated by conversation and reason; K14 halts of the front agent do not stop hand-over runs, because they are the way out of a halted agent.

---

## 4. Data and taint between steps

- Step outputs are stored in Temporal history (as built, and proposed, in the database of K07: 9) encrypted with the `k07.data` key (K18), deleted 30 days after the run ends; long-term traces live in K13 and K12.
- Each output carries the flags of the session that produced it. An `agent` step that receives outputs starts its K06 session with those flags set. Structured extraction outputs carry no `untrusted_input`.
- CEL expressions read only structured values, apart from the input of an agent; free text from untrusted outputs can be passed only as a reference, never into `notify` templates or action parameters marked as content.
- **Structured** are numbers, booleans and strings with a list of values, a format or a pattern for the whole text. **Free text** is what an agent answers without `extraction_schema`, what a person writes into a form, and an input without such a limit. It goes only to an agent, with its flags, or to a person in a task. K07 refuses a definition that reads it anywhere else (2.1).
- What another person than the one of the run has written comes to an agent like a request from somebody else, with `untrusted_input`.

---

## 5. Standard apps

An app entry (K04 kind `app`) contains:

| Part | Example for an ERP |
|---|---|
| Connectors (read) | OData source in K09 for invoices and creditors |
| Action types (write) | `payment.create`, `payment.approve` in K11 |
| Inbound events | `invoice.received` webhook, HMAC-SHA256 with a K18 secret |
| Templates | `invoice-intake` workflow, agent templates for K08 |

Connecting an app means admitting its entry and configuring connectors and the tool in K11. No app logic is rebuilt in Mycelvion.

### 5.1 Campaigns, surveys and attestation

A `campaign` step reaches every member of a group (resolved transitively by K02) with one templated message, for rollouts, policy notices, mandatory training (e.g. EU AI Act Art. 4 literacy) and surveys.

- **Right:** the run's person needs `notify.broadcast` on the audience group (K03, granted to a role such as internal communications in the area tier). Agents never start campaigns on their own; a campaign is a workflow a person starts.
- **Delivery:** K01 queues one message per member and channel and sends with throttling (`rate_per_minute`, Teams and mail limits, K01 LLD 5). Text comes only from the template and structured inputs, never from agent output.
- **Member task (optional):** each member confirms ("read and understood", "training done") in K01. Confirmations are collected and handed to the customer's LMS or HR system as one action per batch (`record_to`, e.g. a package type `lms.attestation`; it names agent, scopes, tool and target like an `action` step), under purpose `compliance-attestation` (GDPR Art. 6(1)(c)). They are never kept in K15 or K16; K07 keeps only counts. That purpose has only the classes `public` and `internal`. A confirmation is `internal`: a fixed form that says who has confirmed what and when, without a text of one's own. Its form says so with `data_class: internal`, because without that it would count as content without a label (8.1).
- **Reminders** go only to members without confirmation, at the listed intervals, until the deadline.
- **Progress** is aggregated (delivered, confirmed, open), shown to the run's person per group of at least 5 people; individual non-confirmation lists go only to the record system, where its own access rules apply.
- **Surveys (decision D3 = A):** a survey is a campaign with a `link` to the connected survey tool. Mycelvion sends invitations and reminders and tracks delivery only; it never receives or stores answers, and the link carries no personal token, so answers cannot be joined to evidence. Reminders then go to everyone until the deadline, or the survey tool reports completion counts only.
- **Evidence:** `k07.campaign` with counts per batch; no per-member content.

---

## 6. Errors

| Code | Meaning |
|---|---|
| `k07.invalid.definition` | Definition fails one of the checks of 2.1 |
| `k07.invalid.expression` | An expression gives no value that its step can use; the run has ended |
| `k07.forbidden.not_admitted` | Definition version not admitted |
| `k07.forbidden.delegation` | No standing delegation for a trigger-started run |
| `k07.invalid.hook_signature` | Inbound hook not verified |
| `k07.forbidden.action_denied` | K11 does not allow an action of the run, already in the preview or when it is declared; the run has ended |
| `k07.conflict.task_done` | Task already completed |
| `k07.conflict.task_ended` | The time of the task is over, or its run has ended |
| `k07.conflict.run_ended` | The run has ended already |
| `k07.conflict.time_over` | A run has ended because something did not happen in the time that the definition gives |
| `k07.conflict.registered` | K04 does not take this version of a definition |
| `k07.conflict.binding_changed` | Bound content changed since the task was created |
| `k07.forbidden.four_eyes` | The caller may not decide this task (run's person or earlier decider) |

### 6.1 When K11 does not allow an action (proposed, L07-7)

A denial is an answer of K11 and no error, so the error of the run cannot name it as its origin (ADR-0042). K07 keeps it with the run as `refusal` ([`k07-workflow.schemas.yaml`](../../../contracts/k07-workflow.schemas.yaml)): the component, the step that ended its decision, the reason of this step and the rules that had a say.

| Who | What they see | Why |
|---|---|---|
| The person of the run | The state, the step, and a sentence: this workflow has ended because it wanted to do something that is not allowed; it has not been done. With it comes the run as the reference for whoever administers the workflow | They have to know what has become of their run, and whom to ask. Why it was denied can say how a check is got round |
| Whoever administers the workflow: a person whom K03 allows `registry.manage` on its entry (its owner, its responsible person and the registry administrators of the area, K04 LLD 3) | The same run, opened by its reference, with `refusal`; only a run that has failed or stands still. Not whom it belongs to, not what somebody has decided in it, no inputs and no outputs | They can correct the definition, the admission or the rule. They have no need to know who has done what (K17) |
| Somebody who is both, as an owner who starts their own workflow | Both together | |
| An agent | Nothing of it, also not in a session of one of them | It must not learn who would deny its action (K11 LLD 3.1) |

- **Rules by their names only.** What a rule says, somebody reads at K11 with `rule.read`.
- **Evidence:** `k07.run` has the component, the step and the reason (`refused_by`, `refused_step`, `refused_reason`), because K11 writes nothing about a dry run (K11 LLD 3.6) and K07 keeps a run only for 30 days.
- **When the action is declared,** K11 decides once more. For the same picture K11 has to give K07 the step, the reason and the rules there too; its contract says only `deny`.

---

## 7. Operations and tests

**The engine** is the unit `k07-temporal`: Temporal, a program that is not ours, with all its services in one process ([K18 LLD](../K18-keys-package-operations/lld-operations.md) 5.1). Its companion lets in only `k07`, and the interface for administrators has no way in. Its state is in a PostgreSQL database of its own, which it reaches through the companion. The workers are part of `k07-workflow`. Both run with 2 instances.

**How a run goes on.** The engine knows one loop, which is the same for every run: the run advances as far as it can, then it waits until its time or until there is news, e.g. a decision. News goes to the engine after the change that it tells about is stored (outbox), and more than one message does no harm. While K07 cannot work, the engine asks again with pauses that grow from a second to a minute; the run stands still and nothing is lost. This is no second attempt of a step, which only the run itself allows (ADR-0034). Without the engine K07 goes on answering: people see their runs and decide tasks, and the runs go on when the engine is back.

Tests: replay determinism of the interpreter, each step kind, decision binding (change voids, later steps use bound values), four eyes, reason required, expiry never approves, "run now" passes all checks, approval timeout, delegation revoked mid-run (stops at next step), taint propagation, hook verification and de-duplication, K14 halt cancels runs in scope. In the stand (`stand check path`): a workflow is registered in the real K04, its author cannot admit it, somebody else does, and then its owner is offered it.

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L07-1 | Graphical editor | Stage 3 in K01, writing the same YAML |
| L07-2 | BPMN import | Not planned; templates cover the pilot cases |
| L07-3 | Whose hand-overs a definition gets (3.2). The event names only the handle of the front agent, and a definition names the front it is for. Nothing yet says that both belong together, or that a front has only one definition; so one that is admitted in another area could get the conversations of its customers | To be confirmed: K07 lets a definition name a front only when K04 says that the agent belongs to the same area and its owner has agreed. `receiveHook` stays not built until this is settled |
| L07-4 | The form of the binding (3.1). K02 and K11 give the method; that several parts become one object is new | To be confirmed: the form `k07.binding/1` |
| L07-5 | What a task needs around the preview (3.1). (a) What becomes of a run when K11 denies the action already in the preview, or would ask somebody else as well. (b) K11 wants to know how far the agent goes alone, and K07 cannot find that out before the step has its task grant: `getDelegation` needs an ID and does not know the agent's ceiling. Until then a person can decide about an action that K11 denies or refers afterwards | To be confirmed: (a) as 3.1 says it; the rule for it exists. (b) K02 tells K07 the autonomy that a grant would have. Until then the task says what could not be checked (3.1), and K11 denies in a dry run only what it would deny with every value (K11 LLD 3.6) |
| L07-6 | Which data class a step has. Every step of a task plan names one (K02 LLD part 2, 4), and K11 decides with it, but a definition had none | To be confirmed: 8.1. The checks at the registration are built |
| L07-7 | Who sees why an action was denied. The answer of K11 has it, and the error of a run has no place for it | To be confirmed, see 6.1. K11 has to say the same about a declaration as in a dry run |

### 8.1 Data class of a step (proposed, L07-6)

- **The author declares it.** Every `agent` and `action` step, and `record_to` of a campaign, has a member `data_class`: the highest class of what goes into the step, and for an agent also of what it may read. Nothing is assumed: a step without it makes the definition invalid.
- **What people write has a class too.** The author can name that of the inputs (`inputs_data_class`) and of each form (`data_class`). Without it, it is that of content without a label in the catalogue of K03 (`default_without_label`). So a lower one is always there to read for whoever admits the definition. The data of an event that starts a run are inputs like all others.
- **It cannot be too low.** It is an upper limit that is checked, not a claim: when the definition is registered (built), the catalogue of K03 has to have each class, the purpose of the definition has to allow it, and no step may read the inputs, a form or the output of an agent step with a higher class than its own. The record of a campaign is not below the form that it records. If an input becomes `confidential` in the next version, the action that reads it has to become so as well, or the version is refused. A class that is higher than necessary can only lead to a denial.
- **Checked again when a run starts,** against the catalogue as it is then. If a class is gone or the purpose does not allow it any more, nothing starts. The same goes for the class of content without a label. The list of what somebody can start does not look at the catalogue, neither for the purpose nor for the classes. Whether K03 allows a step, it says with its plan and when it runs, as always.
- **An agent that starts a workflow** declares `workflow.start` with a class of its own (K11). If that is above the class of the inputs, K07 refuses the start, because the run would treat the values as less than they are.
- **The same everywhere.** K07 names this class in the plan step, in the dry run and in the declaration. K11 takes the class of the target when that is higher (K11 LLD 3.1). On the way nobody raises or lowers it: what is above the class of an agent step does not get into its session.
- **What it needs of K06:** the request that starts a session (`k06.runtime.v1`, `SessionNew`) gets the class of the input, which is the highest one of what the input reads, and `workflow_step` gets a required `data_class`, the limit. K06 keeps to both:
  - A class that the catalogue does not have is `k06.invalid.request`; one that the admission of the agent does not have is `k06.forbidden.not_admitted`.
  - The highest class that the session has read begins with that of the input, so a `generate` below it is refused.
  - A plan with a step above it is `k06.forbidden.plan`. So passages above it are left out and counted in `withheld`, as K06 does it already for a plan step (K06 LLD part 2, 4).
  - Among the `data_classes` that the program of the agent gets are only those up to it.
  - A session that has ended names the highest class that went into it, next to its flags and for the whole output. If it is missing or above the limit, the step fails.

  Until K06 has this, no run can start an agent step.

---

## 9. Deviations

| Topic | Design | Code | Reason |
|---|---|---|---|
| Where the state of a run is kept. **A proposal, which Yves has to confirm** | In the history of the engine, encrypted (1, 4). Each kind of step is an activity | In the database of K07, encrypted with `k07.data`. The engine keeps the identifier of the run and the time at which it goes on, and the interpreter runs in K07 | What somebody did in the run of another person can be pseudonymised there (K17 LLD 2); a history cannot be changed. A run of 90 days survives a new version of the interpreter, because nothing has to be played again. State, evidence and events belong to one transaction. Definitions, checks and contracts are the same either way |
| What is built | All operations of the contract | `registerDefinition` and `listDefinitions`; every other one answers `k07.unavailable.not_built`. The rules that are the same wherever a run keeps its state exist with their tests, and no operation uses them yet: whether inputs and form values fit, the texts of a message in every language, what a task shows, and who may complete it with what | Runs wait for the decision in the first row |
| Many workflows in one area | – | K04 is asked for each workflow that somebody may start, one after the other | K04 answers about one subject at a time; with hundreds of them that would be felt |
| Starts by triggers of K06 | A trigger starts a workflow (3) | None | `k06.runtime.v1` knows only agents as what a trigger starts. An agent that a trigger has started can declare `workflow.start` |
| Instances of the engine | 2 (7) | 1 | The second one finds the first only through the network of the installation, in which its own protocol has no place. While the engine is away no run goes on; afterwards each goes on where it was |
