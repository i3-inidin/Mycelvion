# K07 Workflows and standard apps: high-level design

| | |
|---|---|
| **Version** | 14 Dec 2026, draft 0.2 |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K07, I-06, I-07, I-16; [ADR-0003](../../decisions/ADR-0003.md), [ADR-0004](../../decisions/ADR-0004.md), [ADR-0019](../../decisions/ADR-0019.md); [K04 LLD](../K04-registry-marketplace/lld.md), [K06 LLD](../K06-agent-runtime/lld.md), [K11 LLD](../K11-action-gateway/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K07 runs workflows: triggers, steps and approvals by people. It connects standard apps (ERP, CRM, ticketing, HR, office) instead of rebuilding them. A workflow is the place where agent steps, typed actions and human decisions are put in a fixed, reviewable order.

## 2. Responsibility

- Run versioned workflow definitions admitted in K04: agent steps (K06), action steps (K11), approval and input tasks for people, conditions, waits and notifications.
- Durable execution: a run survives restarts and can wait days for a person.
- Person tasks: inbox in K01 (web, Teams) for approvals and inputs.
- Standard apps: an app entry in K04 bundles the K09 connectors (reading), the K11 action types (writing), inbound event types and workflow templates for one system.
- Inbound app events (webhooks) as workflow and K06 triggers, verified and de-duplicated.

## 3. Boundaries

- K07 never acts with its own rights. Each run belongs to one person (the starter, or the owner of the trigger with a standing delegation); actions run on that person's behalf through K11, with K07 as intermediary in the `act` chain.
- Approvals are the approver's own decisions (K03 `approve`), never delegated (I-06).
- K07 does not store app data; it holds only references and structured step outputs.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Definitions, runs, tasks, inbound hooks | `k07.workflow.v1` (OpenAPI) |
| Provided | Events: run started and ended, task created, completed and ended, event of an app | `k07.events.v1` (AsyncAPI) |
| Used | Admission of workflows and apps | `k04.registry.v1` |
| Used | Agent steps | `k06.runtime.v1` |
| Used | Action steps and approvals | `k11.action.v1` |
| Used | Tokens, delegations | `k02.access-token.v1`, `k02.identity.v1` |
| Used | Person tasks | K01 (inbox, Teams cards) |
| Used | Evidence | `k13.evidence.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K07-D1 | **Temporal** (MIT) as durable execution engine, PostgreSQL persistence, Go workers | Proven durable timers, signals for human tasks, replay; avoids building a workflow engine |
| K07-D2 | **Declarative definitions** (YAML, JSON Schema), interpreted by one generic Temporal workflow; no customer code | Reviewable and admissible in K04; same principle as K06 |
| K07-D3 | **CEL** (Common Expression Language, cel-go) for conditions and mappings | Side-effect-free, bounded evaluation |
| K07-D4 | **Taint propagation:** a step output carries the rule-of-two flags of the session that produced it; the next agent step starts with them | Workflows must not launder untrusted input (I-07) |
| K07-D5 | **Apps are connected, not rebuilt:** reading through K09 connectors, writing only through K11 action types | One door, three guarded crossings |
| K07-D6 | **Inbound hooks** verified per app (HMAC or mTLS), de-duplicated, treated as untrusted input | External content |
| K07-D7 | **Bound decisions:** a decision task can be bound to a hash of the definition version, the run inputs, the step outputs and the action preview it shows; any change voids it. With `four_eyes`, the run's person and earlier deciders in the run cannot decide | A decision means what the decider saw; nobody approves their own request (ADR-0019) |
| K07-D8 | **Same checks on every path:** a run started by hand, by trigger or by hook passes the same K04, K14 and delegation checks; each side effect is checked again when it happens | No "run now" bypass, no stale rights |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Workflow becomes a way around approvals | Approvals are K11 approvals; K03 baseline forbids agents approving; definitions are admitted with four-eyes; decision tasks are bound to content and can require four eyes |
| Long-running runs on stale rights | Every step gets a fresh token and decision; delegation revocation stops runs at the next step |
| Engine dependency | Temporal behind an internal interface; definitions are engine-neutral YAML |
