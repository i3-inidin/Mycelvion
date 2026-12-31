# K21 Reporting system: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.4 (step tokens, reviews of legal holds, reports about components; requests of people about their data; interfaces as in the contracts) |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K21, I-12; [ADR-0005](../../decisions/ADR-0005.md), [ADR-0014](../../decisions/ADR-0014.md); analysis 3.6, 3.7; [K11 LLD](../K11-action-gateway/lld.md), [K20 LLD](../K20-guardians/lld.md), [K15 LLD](../K15-observability-quality/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K21 turns signals about misbehaving **agents and tools** into incidents with an owner and a consequence: revalidation, a halt, or a notification. It is a new development; the reference projects only had parts.

## 2. Responsibility

- **Inputs:** observer findings (H5), rejected content (K11, K20), failed guardian probes, unresolved actions, refused step tokens, obligations past their deadline, anomalies (K15), recurring tool failures (K12).
- **Processing:** group signals into incidents, set severity, assign responsibility (agent owner and responsible person from K02, tool owner from K04).
- **Outputs:** revalidation of the agent in the agent builder (K08) with a block until it passes; K14 halt by rule; notification of the responsible people.
- **Limit:** reports concern agents, tools and the platform itself, never people's performance (I-12).

## 3. Boundaries

K21 does not decide permissions or block actions itself; it asks K14 to halt and K04 to suspend admission.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Incidents, rules, obligations; for K17 what names a person | `k21.incidents.v1` (OpenAPI) |
| Provided | Events: incident opened, escalated, consequence, closed | `k21.report.v1` (AsyncAPI) |
| Consumed | Signals, each as an event of the component that noticed it | `k02.events.v1`, `k05.events.v1`, `k06.events.v1`, `k09.events.v1`, `k10.events.v1`, `k11.events.v1`, `k12.events.v1`, `k13.events.v1`, `k15.events.v1`, `k20.events.v1` |
| Consumed | What became of a consequence | `k04.events.v1`, `k08.events.v1`, `k14.events.v1` |
| Consumed | Requests of people about their data, reviews of legal holds | `k17.events.v1` |
| Used | Halts | `k14.halt.v1` |
| Used | Owners | `k02.identity.v1`, `k04.registry.v1` |
| Used | Rights of people | `k03.decision.v1` |
| Used | Evidence | `k13.evidence.v1` |
| Used | Legal holds, and the confirmation of what was handed over or erased | `k17.privacy.v1` |

K04 and K08 take a revalidation from the events of K21 and K04; K21 only asks the check of K04 whether there is something to block. Only K21 publishes under its own subjects (ADR-0036), so other components report with their own events.

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K21-D1 | **Own Go service**, PostgreSQL, event-driven | Fits the platform; low volume |
| K21-D2 | **Rules as data** (signal pattern → severity → consequence), versioned and evidenced | Consequences such as halts must be traceable |
| K21-D3 | **Revalidation is a blocking state** in K04: the agent cannot start new runtimes until the reported cases pass in K08 | HLD K21 |
| K21-D4 | **No person dimension**: incidents reference agents, tools, action types; the principal appears only as a pseudonym in linked evidence | I-12 |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Alert fatigue | Grouping windows, severity thresholds, de-duplication |
| Misuse to monitor employees | No person dimension, co-determination review of rules (K17) |
| Halt rules too aggressive | Rules in shadow mode first; halts by rule limited to agent, tool or action type scope |
