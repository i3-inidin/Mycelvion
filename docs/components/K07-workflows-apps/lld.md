# K07 Workflows and standard apps: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.6 (the engine as a program that is not ours, 7; deviations of the code, 9); draft 0.5 (hand-over hooks from K01 front, 3.2, ADR-0029; campaigns, surveys and attestation 5.1; workflow starts by agents) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k07-workflow.openapi.yaml`](../../../contracts/k07-workflow.openapi.yaml), [`k07-definition.schema.yaml`](../../../contracts/k07-definition.schema.yaml), [`k07-events.asyncapi.yaml`](../../../contracts/k07-events.asyncapi.yaml); evidence type `k07.run` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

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
| Workers | One generic workflow type interprets the admitted definition version; one activity per step kind |
| Task inbox | Person tasks; K01 shows them in the web app and as Teams adaptive cards |
| Hook intake | Inbound app events: signature or mTLS check, schema, de-duplication by event id, then trigger matching |

---

## 2. Definition

A definition is YAML that validates against [`k07-definition.schema.yaml`](../../../contracts/k07-definition.schema.yaml). Example:

```yaml
name: invoice-intake
version: 1.2.0
purpose: payment-run
inputs: { invoice: { type: string, pattern: "^INV-[0-9]+$" } }
steps:
  - id: extract
    kind: agent
    agent: invoice-reader
    input: "inputs.invoice"
    extraction_schema: { $ref: "#/schemas/invoice" }   # structured extraction (K06 4.1)
  - id: check
    kind: condition
    when: "steps.extract.output.amount_cents <= 500000"
    then: create
    else: escalate
  - id: create
    kind: action
    action_type: payment.create
    params: "{'invoice': inputs.invoice, 'amount_cents': steps.extract.output.amount_cents, 'currency': steps.extract.output.currency, 'creditor': steps.extract.output.creditor}"
  - id: escalate
    kind: task
    assignee: { group: accounts-payable }
    form: { $ref: "#/schemas/review" }
    timeout: P3D
```

| Step kind | Effect |
|---|---|
| `agent` | Starts a K06 session in mode `workflow`; output is the session's answer, or a structured object if `extraction_schema` is set |
| `action` | Declares a K11 action on behalf of the run's person; K11 decides, asks for approval if the rulebook requires it, issues the token and executes |
| `task` | A person task (input form or decision) for a person or group in the area; completes on submit or times out |
| `condition` | CEL expression on inputs and step outputs; chooses the next step |
| `wait` | Timer (ISO 8601 duration) or an event with a CEL filter |
| `notify` | Message to people through K01; text from a template, never from untrusted output |
| `campaign` | Company-wide message to every member of a group, with optional per-member confirmation, reminders and aggregated progress (5.1) |

Limits: at most 50 steps, no loops except `retry` per step (max 5), run duration ≤ 90 days.

---

## 3. Whose run

- A run belongs to exactly one person: the starter in K01, or the owner of the trigger. Trigger-started runs need that person's standing delegation for the workflow's agents and action types and a standing order the person signed for the workflow's trigger. **Each step is a mandate** (`workflow_step`, ADR-0020): K07 asks K02 for the task grant of that step (≤ 1 h), declaring the scopes the step definition names; the agent or K07 files the step's task plan and obtains single-use step tokens; K07 closes the grant when the step completes.
- Action steps run under the step's signed plan; where K07 itself calls a crossing, it does so as intermediary (outer `act`, K02 5.4) with the step token, and K03 sees the run's person as principal.
- A `task` for another person is that person's own decision in their own session; it is not a delegation. If it approves a K11 action, it is a K11 approval (`approve` in K03).
- Every start path (K01 start, "run now", K06 trigger, inbound hook, and an agent session declaring the K11 action type `workflow.start`, K06 LLD 2.2) passes the same checks: definition admitted (K04), no K14 halt in scope, valid delegation. Each `action` step is checked again by K03 and K11 when it runs, not only when the run started.

### 3.1 Decision tasks (ADR-0019)

A `task` step may contain a `decision` block ([`k07-definition.schema.yaml`](../../../contracts/k07-definition.schema.yaml)):

```yaml
  - id: approve-payment
    kind: task
    assignee: { group: accounts-payable }
    form: { $ref: "#/schemas/review" }
    outcomes: [approve, reject]
    timeout: P2D
    decision:
      binds_to: [definition, inputs, outputs, preview]
      four_eyes: true
      reason_required: true
```

- **Binding:** when the task is created, K07 computes a hash over the parts named in `binds_to`. `outputs` covers the outputs of earlier steps that the task shows. `preview` covers the K11 action preview with its parameters already evaluated. The hash is stored with the task and shown in K01; completion is refused with `k07.conflict.binding_changed` if the hash no longer matches. A step after the task uses the bound values, never values evaluated again later.
- **Frozen selection:** if the next action works on a set of objects (e.g. a query), the set is resolved into ids before the task is created and is part of the preview. Objects that appear later are not covered.
- **Four eyes:** with `four_eyes: true`, the run's person and every person who completed an earlier decision task of the same run cannot complete the task (`k07.forbidden.four_eyes`).
- **Reason:** with `reason_required: true`, completion needs a `reason` (≤ 2,000 characters). K07 stores the reason with the task; `k07.run` records its hash and the binding hash.
- **Expiry:** an undecided task ends at `timeout` as `timed_out`; the run takes the `else` path or ends. It never counts as approved.

### 3.2 Hand-over hooks from K01 front (ADR-0027, ADR-0029)

Front conversations (chat, mail, form, agent endpoint, calls) are handed to people by K01, not by the front agent (K01 LLD part 2, 4 step 6). K01 posts event `k01.handover` ([`k01-events.asyncapi.yaml`](../../../contracts/k01-events.asyncapi.yaml)) to the hook intake `/v1/hooks/k01-front` over mTLS with the `k01-front` or `k01-voice` certificate; no other sender is accepted for this event type. Each front agent has one admitted hand-over definition with trigger `k01.handover` and its front's handle as filter.

- The definition may contain only `task` steps for groups of the service account's user list, and `wait` steps. Such a run acts for nobody: it shows a case to people. It therefore needs no standing delegation and no standing order, and belongs to the service account's owner (accountable, ADR-0025). K07 refuses to bind the trigger `k01.handover` to a definition with an `agent` or `action` step.
- Inputs: the event's data (conversation, channel, front, level, bound reference, reason, agent note with flag `untrusted_input`, contact for the answer, and for calls the hand-over kind and the transcript reference with consent only).
- What the person then does (answer the customer, change a contract) runs in their own session under their own rights.
- Hooks are de-duplicated by conversation and reason; K14 halts of the front agent do not stop hand-over runs, because they are the way out of a halted agent.

---

## 4. Data and taint between steps

- Step outputs are stored in Temporal history encrypted with the `k07.data` key (K18), deleted 30 days after the run ends; long-term traces live in K13 and K12.
- Each output carries the flags of the session that produced it. An `agent` step that receives outputs starts its K06 session with those flags set. Structured extraction outputs carry no `untrusted_input`.
- CEL expressions read only structured values; free text from untrusted outputs can be passed only as a reference, never into `notify` templates or action parameters marked as content.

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
- **Member task (optional):** each member confirms ("read and understood", "training done") in K01. Confirmations are collected and handed to the customer's LMS or HR system as one action per batch (`record_to`, e.g. a package type `lms.attestation`), under purpose `compliance-attestation` (GDPR Art. 6(1)(c)). They are never kept in K15 or K16; K07 keeps only counts.
- **Reminders** go only to members without confirmation, at the listed intervals, until the deadline.
- **Progress** is aggregated (delivered, confirmed, open), shown to the run's person per group of at least 5 people; individual non-confirmation lists go only to the record system, where its own access rules apply.
- **Surveys (decision D3 = A):** a survey is a campaign with a `link` to the connected survey tool. Mycelvion sends invitations and reminders and tracks delivery only; it never receives or stores answers, and the link carries no personal token, so answers cannot be joined to evidence. Reminders then go to everyone until the deadline, or the survey tool reports completion counts only.
- **Evidence:** `k07.campaign` with counts per batch; no per-member content.

---

## 6. Errors

| Code | Meaning |
|---|---|
| `k07.invalid.definition` | Definition fails the schema or CEL compilation |
| `k07.forbidden.not_admitted` | Definition version not admitted |
| `k07.forbidden.delegation` | No standing delegation for a trigger-started run |
| `k07.invalid.hook_signature` | Inbound hook not verified |
| `k07.conflict.task_done` | Task already completed |
| `k07.conflict.binding_changed` | Bound content changed since the task was created |
| `k07.forbidden.four_eyes` | The caller may not decide this task (run's person or earlier decider) |

---

## 7. Operations and tests

**The engine** is the unit `k07-temporal`: Temporal, a program that is not ours, with all its services in one process ([K18 LLD](../K18-keys-package-operations/lld.md) 5.1). Its companion lets in only `k07`, and the interface for administrators has no way in. Its state is in a PostgreSQL database of its own, which it reaches through the companion. The workers are part of `k07-workflow`. Both run with 2 instances.

Tests: replay determinism of the interpreter, each step kind, decision binding (change voids, later steps use bound values), four eyes, reason required, expiry never approves, "run now" passes all checks, approval timeout, delegation revoked mid-run (stops at next step), taint propagation, hook verification and de-duplication, K14 halt cancels runs in scope.

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L07-1 | Graphical editor | Stage 3 in K01, writing the same YAML |
| L07-2 | BPMN import | Not planned; templates cover the pilot cases |

---

## 9. Deviations

| Topic | Design | Code | Reason |
|---|---|---|---|
| Instances of the engine | 2 (7) | 1 | The second one finds the first only through the network of the installation, in which its own protocol has no place. While the engine is away no run goes on; afterwards each goes on where it was |
