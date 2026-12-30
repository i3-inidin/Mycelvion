# K16 Costs and limits: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.2 (interfaces) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K16, I-12; [ADR-0007](../../decisions/ADR-0007.md), [ADR-0009](../../decisions/ADR-0009.md), [ADR-0013](../../decisions/ADR-0013.md), [ADR-0017](../../decisions/ADR-0017.md) (O-02); [K10 HLD](../K10-model-gateway/hld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K16 attributes costs and enforces **budgets and limits**: how much may be spent on models per area, group, user and agent, and (from O-02) quantitative limits on actions such as daily amounts or read budgets. It answers "is there still room for this?" before a call or action and records what was actually used.

## 2. Responsibility

- **Budgets with hard stop**, tiered per area, group, user and agent (e.g. apprentices, business units, research).
- **Reservations** before a model call or action, **commit** of actual usage afterwards, release of the rest.
- **Limits** moved from the Actarius rulebook (O-02): counters per period, e.g. payment amount per day, mails per recipient per day, retrievals per hour for an agent.
- **Attribution** of every cost to area, group, user (pseudonym), agent and task type.
- **Reports** aggregated per area, group and task type; per-person figures only for the person themselves and for enforcement (I-12, ADR-0009).
- **Exports** in the FinOps FOCUS format. Prices are K10's; K16 receives costs in EUR cents (LLD L16-1).

## 3. Boundaries

- K16 does not decide who may do something (K03) or what content may go out (K11).
- K16 does not route; K10 uses K16's answer as one input.
- K16 never reports on individual people's performance or usage to others.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Reservations, commits, limit checks, budgets, reports | `k16.budget.v1` (OpenAPI) |
| Provided | Events: threshold reached, budget exhausted, period reset | `k16.events.v1` (AsyncAPI) |
| Used | Facts (groups, areas) | `k02.identity.v1` |
| Used | Who may read and change budgets, limits and reports | `k03.decision.v1` |
| Used | Data requests, legal holds and confirmations | `k17.events.v1`, `k17.privacy.v1` |
| Used | Evidence | `k13.evidence.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K16-D1 | **Own service in Go** with PostgreSQL; counters per budget and period | Small, latency-critical, and must be exact; no fitting open-source component covers budgets plus action limits |
| K16-D2 | **Reserve–commit–release** with leases | Hard stop without overspending; abandoned reservations expire |
| K16-D3 | **Most restrictive budget wins**: a call must fit every applicable budget (user, group, agent, area) | Tiered budgets without priority rules |
| K16-D4 | **Limits as counters with a period**, defined per area by administrators, referenced by name from K11 | O-02: quantities are K16's, roles K03's, content K11's |
| K16-D5 | **Aggregated reporting only**, per-person values visible to the person | I-12, ADR-0009, co-determination |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| K16 outage blocks model calls | ≥ 2 instances; short local grace allowance per instance (configurable, default 0 for hard budgets) |
| Contention on hot counters | Sharded counters per instance with periodic reconciliation for soft budgets; serialised counters for hard limits |
| Misuse of usage data for performance monitoring | No per-person reports to others; access to raw data only through K17 |
