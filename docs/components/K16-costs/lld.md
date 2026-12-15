# K16 Costs and limits: low-level design

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.2 (cost caps for calls, ADR-0029) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k16-budget.openapi.yaml`](../../../contracts/k16-budget.openapi.yaml), [`k16-events.asyncapi.yaml`](../../../contracts/k16-events.asyncapi.yaml); evidence type `k16.limit` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Budget service | Reservations, commits, releases, limit checks | Go, ≥ 2 instances |
| Store | Budgets, limits, counters per period, reservations, usage records | PostgreSQL (CloudNativePG) |
| Reporter | Aggregates per area, group, task type; FOCUS export | Go job, hourly |

---

## 2. Data model

| Entity | Fields | Notes |
|---|---|---|
| `budget` | id, scope (`area`, `group`, `user`, `agent`), subject, currency, amount per period, period (`day`, `week`, `month`), kind (`hard`, `soft`), thresholds (e.g. 80 %, 100 %) | User budgets usually come from a group default ("each member of group X: 20 EUR per month") |
| `limit` | id, area, name (referenced by K11), unit (`count`, `amount_cents`), maximum per period, period, key (`agent`, `principal`, `agent+recipient`, …) | From O-02, e.g. `payments.daily-amount`, `mail.per-recipient-day` |
| `counter` | budget or limit, period start, key, used, reserved | One row per period and key |
| `reservation` | id, counters, amount, expires (lease, default 5 min), run, state (`open`, `committed`, `released`, `expired`) | |
| `usage` | time, area, group, principal pseudonym, agent, task type, model, tokens, cost, run | Raw records; retention 13 months; per-person rows accessible only via K17 |

---

## 3. Flows

### 3.1 Model call (K10)

1. `POST /v1/reservations` with subject (from the access token: principal, agent, area), groups (from K02 facts), estimated amount and task type.
2. K16 finds all applicable budgets (user, each group, agent, area). The call must fit **every** hard budget (K16-D3). Soft budgets only produce threshold events.
3. If it fits, counters' `reserved` increase in one transaction; the reservation id is returned. If not, `k16.forbidden.budget` with no detail about which budget (the person can see their own status in K01).
4. After the call, `POST /v1/reservations/{id}/commit` with the actual amount; the difference is released. Unused reservations expire with their lease.

### 3.2 Action limits (K11, stage 2)

K11 asks `POST /v1/limits/check` with limit names and the quantities of the declared action (e.g. amount 12,000 EUR, 1 mail to recipient X). K16 checks and **reserves** them like a budget; K11 commits after execution or releases when the action is not executed. Order: K03 → **K16** → K11 rulebook → approval → K19 token (ADR-0017). Each check writes `k16.limit` to K13.

### 3.2a External channels (ADR-0027)

Front agents get cost caps per conversation, per verified domain or partner, per channel and per day, checked like model budgets; when a cap is reached, K01 answers with `429` and K21 gets a signal. Caps are set per front agent in the area "public front". For calls (ADR-0029) the cap per call also counts speech (K10 `transcribe`, `speak`) and the telephony minutes that the voice adapter reports at call end; when it is reached, K01 hands the caller to a person (K01 LLD part 3, 7).

### 3.3 Periods

Periods are calendar-based in the installation's time zone. At period start, new counter rows are created lazily; event `k16.period.reset`.

---

## 4. Reports and privacy

| Report | Content | Visible to |
|---|---|---|
| Area and group | Cost and usage per area, group, task type, model, day | Area administrators, finance role |
| Agent | Cost per agent definition | Owner and responsible person of the agent |
| Own usage | The person's own consumption against their budgets | The person |
| FOCUS export | Aggregated per group and task type | Finance role |

No report shows other people's individual usage (I-12, ADR-0009). Groups smaller than 5 people are merged into "other" in reports to prevent re-identification (configurable, co-determination).

---

## 5. Operations and failure cases

| Item | Value |
|---|---|
| Latency target | Reservation p99 ≤ 10 ms |
| Throughput | 2,000 reservations/s per installation (standard profile) |
| Hot counters | Group and area counters updated with `SELECT … FOR UPDATE` on one row per period; for > 500 calls/s per counter, soft budgets switch to sharded counters reconciled every second |
| K16 down | K10 halts budgeted calls; optional grace allowance per instance (default 0) |
| Lease expiry | Reservations of crashed callers are released after 5 min |
| K13 down | Limit checks for actions halt (I-03); budget reservations for models continue, because K10 writes `f.model` with cost anyway |

---

## 6. Tests

Concurrency (no overspend with 1,000 parallel reservations against one budget), tiered budgets (most restrictive wins), lease expiry, period change at midnight and month end, reports without per-person data, small-group merging, contract tests.

---

## 7. Open points

| No. | Point | Proposal |
|---|---|---|
| L16-1 | Currency and price updates | Prices in EUR; provider prices in USD converted daily (ECB reference rate) |
| L16-2 | Budget sharing for background jobs without a person | Charged to the area budget and the agent |
