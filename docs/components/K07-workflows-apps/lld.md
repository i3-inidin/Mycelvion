# K07 Workflows and standard apps: low-level design

| | |
|---|---|
| **Version** | 14 Dec 2026, draft 0.1 |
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

Limits: at most 50 steps, no loops except `retry` per step (max 5), run duration ≤ 90 days.

---

## 3. Whose run

- A run belongs to exactly one person: the starter in K01, or the owner of the trigger. Trigger-started runs need that person's standing delegation for the workflow's agents and action types; each run gets a task grant per step (≤ 1 h).
- Action steps use token exchange with K07 as intermediary (outer `act`, K02 5.4); K03 sees the run's person as principal.
- A `task` for another person is that person's own decision in their own session; it is not a delegation. If it approves a K11 action, it is a K11 approval (`approve` in K03).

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

---

## 6. Errors

| Code | Meaning |
|---|---|
| `k07.invalid.definition` | Definition fails the schema or CEL compilation |
| `k07.forbidden.not_admitted` | Definition version not admitted |
| `k07.forbidden.delegation` | No standing delegation for a trigger-started run |
| `k07.invalid.hook_signature` | Inbound hook not verified |
| `k07.conflict.task_done` | Task already completed |

---

## 7. Operations and tests

Temporal service (frontend, history, matching) and workers with 2 instances each; PostgreSQL. Tests: replay determinism of the interpreter, each step kind, approval timeout, delegation revoked mid-run (stops at next step), taint propagation, hook verification and de-duplication, K14 halt cancels runs in scope.

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L07-1 | Graphical editor | Stage 3 in K01, writing the same YAML |
| L07-2 | BPMN import | Not planned; templates cover the pilot cases |
