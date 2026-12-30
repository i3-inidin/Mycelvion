# K16 Costs and limits: low-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.3 (amounts 2.1, commits, undefined limits, events 3.4, measurement for K15 3.5, administration and FOCUS 4.1 and 4.2, data requests, erasure and end of retention 4.3, deviations 8; cost caps for calls, ADR-0029) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k16-budget.openapi.yaml`](../../../contracts/k16-budget.openapi.yaml), [`k16-events.asyncapi.yaml`](../../../contracts/k16-events.asyncapi.yaml); errors in [`k16-errors.yaml`](../../../contracts/k16-errors.yaml); evidence types `k16.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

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
| `budget` | id, area, scope (`area`, `group`, `user`, `agent`), subject, amount per period, period (`day`, `week`, `month`), kind (`hard`, `soft`), thresholds (default 80 % and 100 %) | User budgets usually come from a group default ("each member of group X: 20 EUR per month"): scope `user` with subject `group:<id>`, and every member has a counter of their own |
| `limit` | id, area, name (referenced by K11), unit (`count`, `amount_cents`), maximum per period, period, key (`agent`, `principal`, `agent+recipient`, …) | From O-02, e.g. `payments.daily-amount`, `mail.per-recipient-day` |
| `counter` | budget or limit, period start, key, used, reserved, thresholds already announced, exhausted; for groups and agents the first people behind the amount, as many as a figure needs (section 4) | One row per period and key; values of limit keys (recipients, targets) only as hashes; deleted 8 days after the period |
| `reservation` | id, component that made it, counters, amount, expires (lease, default 5 min), run, state (`open`, `committed`, `released`, `expired`) | Deleted 7 days after its end |
| `usage` | time, area, groups of the person that have a budget in the area, principal pseudonym, agent, task type, model, tokens, cost, run | Raw records, one per committed call, with the time of its reservation; retention 13 months; per-person rows accessible only via K17 |

### 2.1 Amounts

A model call often costs less than a cent. Costs are therefore numbers in EUR cents with fractions; K16 counts them as whole numbers in steps of 0.0001 cent and rounds up, so sums are exact and never too low. Amounts of budgets and quantities of limits are whole numbers. EUR is the only currency: whoever has prices in another one converts them before it asks (L16-1).

---

## 3. Flows

### 3.1 Model call (K10)

1. `POST /v1/reservations` with estimated amount and task type. Person, agent and area come from the access token, the groups from K02 facts; K16 asks for them only if the area has a budget for which they matter, and keeps them as long as K02 allows.
2. K16 finds all applicable budgets of the area (the area's, each group's, the person's own, the group defaults for the person, the agent's). The call must fit **every** hard budget (K16-D3): used, reserved and estimated amount together stay within its amount. Soft budgets only produce threshold events. Where no budget applies, the reservation is granted, and its cost is recorded all the same.
3. If it fits, counters' `reserved` increase in one transaction; the reservation id is returned. If not, `k16.forbidden.budget` with no detail about which budget (the person can see their own status in K01).
4. After the call, `POST /v1/reservations/{id}/commit` with the actual amount; the difference is released. Unused reservations expire with their lease.

Commit and release come from the component that made the reservation, on its own account: the token of the person may be over by then, the cost has arisen anyway. For the same reason a commit counts in full when it is higher than the reservation or comes after the lease, in the period of the reservation. A hard budget is therefore exceeded by exactly as much as estimates were too low. After a release a commit is a contradiction (`k16.conflict.state`), and a commit of a reservation K16 does not know is refused (`k16.forbidden.reservation`); neither is swallowed, because a cost would be missing. The same commit twice gets the same answer. A repeated reservation (same `Idempotency-Key`) gets the first answer and reserves nothing new.

### 3.2 Action limits (K11, stage 2)

K11 asks `POST /v1/limits/check` with limit names and the quantities of the declared action (e.g. amount 12,000 EUR, 1 mail to recipient X). K16 checks and **reserves** them like a budget; K11 commits after execution or releases when the action is not executed. Order: K03 → **K16** → K11 rulebook → approval → K19 token (ADR-0017). Each check writes `k16.limit` to K13 before anything is reserved for good and before the answer.

- All limits of an action fit, or nothing is reserved.
- Agent and principal come from the token, the values of the other keys (recipient, recipient domain, target, tool) from K11. A mail to several recipients counts for each of them. Recipients and domains are compared without regard to upper and lower case. A value that a limit needs and K11 does not send is `k16.invalid.request`, and so is an action that would count in more than 1,000 counters: K11 splits it.
- **A limit that the area has not defined denies.** An action type names its limits (K11 LLD 2.1); without a definition it would run without any. The answer and the entry name the missing limit, so that an administrator sees what to define.

### 3.2a External channels (ADR-0027)

Front agents get cost caps per conversation, per verified domain or partner, per channel and per day, checked like model budgets; when a cap is reached, K01 answers with `429` and K21 gets a signal. Caps are set per front agent in the area "public front". For calls (ADR-0029) the cap per call also counts speech (K10 `transcribe`, `speak`) and the telephony minutes that the voice adapter reports at call end; when it is reached, K01 hands the caller to a person (K01 LLD part 3, 7).

### 3.3 Periods

Periods are calendar-based in the installation's time zone (setting `MYCELVION_K16_TIME_ZONE`, default UTC); a week starts on Monday. A day on which the clock changes has 23 or 25 hours, and the hour that comes twice has two counters. At period start, new counter rows are created lazily; event `k16.period.reset`.

### 3.4 Events and entries

| Event | When |
|---|---|
| `k16.budget.threshold` | The used amount reaches a threshold; once per counter, period and threshold |
| `k16.budget.exhausted` | A hard budget refuses for the first time in a period, or is used up |
| `k16.period.reset` | A day, a week or a month begins |

Every consumer receives every event. Nothing is therefore published about user budgets and group defaults: K01 reads a person's own state with `GET /v1/budgets?mine=true`. Thresholds of groups and agents are published only if at least five people are behind the amount (section 4); one that is reached before follows as soon as there are enough. A person is behind an amount from the first commit on. K13 gets `k16.budget` with `exhausted` for budgets of every scope; the entry names the budget, not the person. Events and these entries wait in the transaction of the change and are sent afterwards, so none is lost.

### 3.5 Measurement for K15

K15 warns when 90 % of the budget of an area are used (K15 LLD 3). It does not follow the events for that: K16 reports the measurement `budgets.used`, the share of every area budget that is used in the running period, by area, kind and period. Nothing is measured about budgets of groups, agents and people, because a measurement cannot say how many people are behind it.

---

## 4. Reports and privacy

| Report | Content | Visible to |
|---|---|---|
| Area and group | Cost and usage per area, group, task type, model, day | Area administrators, finance role (K03 action `cost.read`) |
| Agent | Cost per agent definition | Owner and responsible person of the agent |
| Own usage | The person's own consumption against their budgets | The person |
| FOCUS export | Aggregated per group and task type | Finance role (`cost.read`) |

No report shows other people's individual usage (I-12, ADR-0009). Groups smaller than 5 people are merged into "other" in reports to prevent re-identification (configurable, co-determination). The rule holds for every row, whatever it stands for:

- What counts is the number of different people behind the row in the chosen range. Rows with too few go into `other`; as long as `other` itself has too few, the row with the lowest cost joins it, in the end all of them. A row that holds only the usage of services concerns nobody and is shown.
- Costs without the attribute of the report, e.g. without an agent, are in `other` too, so the rows add up to the area.
- The sum of the area is always shown: whoever sets its budget has to know it, and it names nobody.
- A cost counts in every group of its person that has a budget in the area, so rows by group can add up to more than the area.
- A range counts in whole days, so that nobody can cut out a single call. It cannot begin before the time for which usage is kept: such a report would look complete and not be it.
- The list of budgets follows the same rule: amounts of group and agent budgets are missing as long as fewer than five people are behind them, those of user budgets always. Whether a budget of an area, group or agent is exhausted is shown. With `mine`, everybody sees the budgets that apply to them and what they alone have used and reserved there, from their own records; whether such a budget is exhausted depends on all its people.

### 4.1 Administration

Budgets and limits belong to an area. Whoever creates, changes or deletes one needs the K03 action `cost.manage` on the `CostScope` of the area; reading needs `cost.read`. The default policy set grants both to the group `cost-admins`; no agent can have them. Every change writes `k16.budget` or `k16.limit-definition` with the new values before it takes effect, which is the change history for the review role (K17 LLD 4). What can change is the amount, kind and thresholds of a budget and the maximum of a limit; anything else would count something different and is a new budget or limit.

- The usage of the running period stays. After a change of the amount, others hear at once which thresholds are reached now; one that no longer holds is announced again when it is reached again.
- What was used before a budget was set does not count in it: nobody knows any more in which groups it would have counted.
- A deleted budget or limit takes its counters with it. Usage stays recorded, and what still runs ends as usual.
- A subject with which nothing could count, e.g. a person in a budget for an agent, is `k16.invalid.request`. Whether a person, a group or an agent exists, K16 does not know; K01 offers those that K02 and K04 have.

### 4.2 FOCUS export

One row per calendar month, combination of groups and task type; per month, rows with too few people are merged into one with the task type `other` and without groups. The file has the mandatory columns of the FinOps FOCUS 1.5 dataset Cost and Usage and a few of its own. K16 has the costs of the installation, not the invoices of the providers, so the file does not claim conformance: it joins into FOCUS tools beside the providers' own exports without counting anything twice.

| Column | Value |
|---|---|
| `BillingAccountId`, `BillingAccountName` | Area; name empty |
| `BillingPeriodStart`, `BillingPeriodEnd`, `ChargePeriodStart`, `ChargePeriodEnd` | The month of the installation's time zone and the part of it in the range, written in UTC |
| `BillingCurrency` | `EUR` |
| `BilledCost` | 0: K16 issues no invoice, and FOCUS asks for 0 then |
| `EffectiveCost`, `ListCost`, `ContractedCost` | Cost in EUR |
| `ChargeCategory`, `ChargeClass`, `ChargeDescription` | `Usage`; empty; task type in words |
| `ServiceCategory`, `ServiceName`, `ServiceProviderName`, `HostProviderName`, `InvoiceIssuerName` | `AI and Machine Learning`; `Model gateway`; `Mycelvion`; empty; `Mycelvion` |
| `PricingQuantity`, `PricingUnit` | Empty: a row holds models with different units |
| `x_GroupIds`, `x_TaskType`, `x_Calls`, `x_InputTokens`, `x_OutputTokens` | Own columns; group ids as a JSON list |

### 4.3 Data requests and the end of retention (K17)

K16 is a holder of personal data (K17 LLD 2). It takes the requests of people from the events of K17 and works on them on its own account, as every holder does (K17 LLD 3.2):

| Kind | What K16 does | Confirmation |
|---|---|---|
| Access | Offers the usage records of the person to K17 under `GET /v1/data-requests/{request}/usage` | `done` with this address, or `nothing_held` |
| Erasure | Deletes at once: usage records, reservations that have ended, counters, budgets for this person alone, and the answers kept for repeated requests | `done`, or `nothing_held` |
| Rectification, objection | Nothing by itself: records are measurements of calls, not statements about the person. The data protection officer decides | `partial` with this note, or `nothing_held` |

What stays after an erasure names neither the person nor their groups, agent or run:

- The sum of the usage per area, day, task type and model, so that the costs of the area remain right. In reports all that stays in this way counts as the usage of one person, so it is never shown by itself.
- Reservations whose commit can still come: a call that runs has to say what it cost.
- The place of the person among those behind the budget of a group or an agent. An amount behind which there are five people can still be shown.

Counters of the running period go as well. They would hold nobody to a budget any more: after the erasure K02 knows the person under a new pseudonym, for which every budget begins anew. For the same reason a budget for this person alone has no use; its deletion writes `k16.budget`, which waits in the transaction like the entries in 3.4.

**Second look.** Somebody can still be at work while K16 erases them: K02 ends their sessions for the same request, but calls that have begun go on. An hour later, when all their tokens and leases are over, K16 looks again. It confirms the erasure as soon as such a look finds nothing new.

**End of retention.** K16 deletes what is older than section 2 says. The limits are beginnings of days and move an hour after midnight, so no report loses its first day while it is computed. After a failure K16 tries again every minute.

**Legal holds.** Before K16 deletes rows of a person, for a request or at the end of retention, it asks K17 (K17 LLD 3.1). Rows under a hold stay; a request is then confirmed with `refused_legal_hold` and completed when the hold is gone. Without an answer of K17 rows of people stay too, and the unit's health says so. Rows of services and rows without a person are deleted all the same.

---

## 5. Operations and failure cases

| Item | Value |
|---|---|
| Latency target | Reservation p99 ≤ 10 ms |
| Throughput | 2,000 reservations/s per installation (standard profile) |
| Hot counters | Group and area counters updated with `SELECT … FOR UPDATE` on one row per period; for > 500 calls/s per counter, soft budgets switch to sharded counters reconciled every second |
| K16 down | K10 halts budgeted calls; optional grace allowance per instance (default 0) |
| Lease expiry | Reservations of crashed callers are released after 5 min: whoever reads one sees `expired` at once, its room is free within a second |
| K13 down | Limit checks for actions and changes of budgets and limits halt (I-03); budget reservations for models continue, because K10 writes `f.model` with cost anyway. What waits for K13 takes at most half of the connections to the database, so a slow K13 does not hold up reservations |
| K02 down | Reservations for which the groups of a person matter halt as soon as the facts K16 has are over (10 s); without such budgets in the area nothing changes |
| K03 down | Administration and reports halt; a person's own budgets, reservations and limit checks continue |
| K17 down | Data requests wait; nothing personal is deleted; the health report says both |
| Event transport down | Events wait in the database of K16 and follow later |

---

## 6. Tests

Concurrency (no overspend with 1,000 parallel reservations against one budget), tiered budgets (most restrictive wins), lease expiry, period change at midnight and month end, reports without per-person data, small-group merging, contract tests, an erasure that leaves the sums as they are, the end of retention with and without a legal hold.

---

## 7. Open points

| No. | Point | Proposal |
|---|---|---|
| L16-1 | Currency and price updates | K16 counts EUR cents and has no prices. Provider prices in USD are converted by K10, which keeps them, daily with the ECB reference rate |
| L16-2 | Budget sharing for background jobs without a person | Charged to the area budget and the agent; a service account counts as itself in user budgets that name it |
| L16-3 | Calls inside a larger reservation: K02 reserves for a filed plan (K02 LLD part 2), K06 for a session (stage 2), and K10 is to charge its calls to that | `reserve` gets an optional reservation to charge to; the part is taken from it and not reserved twice. With stage 2 |
| L16-4 | The rule for rows holds within one report. Two reports whose ranges differ by one day show the usage of a group on that day, even if fewer than five people used something then; so do, where they overlap, reports by different attributes and two groups with nearly the same people | Reports by group only for whole weeks or months, if the works council asks for it |

---

## 8. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| Reporter, an hourly job (1) | A report is computed from the usage records when somebody asks for it; if that takes longer than 30 s, it is refused and never cut | How many different people are behind a row cannot be added up from prepared sums. A second copy of the usage needs a measurement that shows the first is too slow |
| Sharded counters for soft budgets above 500 calls/s (5) | Every counter is one row under a lock | A second way of counting needs a measurement that shows the first is too slow |
| Caps of external channels (3.2a), reservations inside a larger one (L16-3) | Not built | They come with their callers, in stages 2 and 3 |
