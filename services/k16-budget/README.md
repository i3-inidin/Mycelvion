# k16-budget

## Purpose

Reserves, counts and limits the costs and the number of actions. Design: [HLD](../../docs/components/K16-costs/hld.md), [LLD](../../docs/components/K16-costs/lld.md).

Built so far: reservations for the costs of calls, from the estimate to the commit, against the budgets of an area, its groups, its people and its agents; checks of actions against the limits of an area; the administration of budgets and limits; reports about costs, as rows or as a FOCUS export; and what a person can ask of their data, which goes by itself when it is too old.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k16.budget.v1` | 0.3 | provided |
| `k16.events.v1` | 0.2 | published |
| `k02.identity.v1` | – | called: `getFacts` for the groups of a person; tokens through [go-trust](../../libs/go-trust/README.md) |
| `k03.decision.v1` | – | called through [go-trust](../../libs/go-trust/README.md): `cost.read` and `cost.manage` on the `CostScope` of an area |
| `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |
| `k15.telemetry.v1` | 0.20 | reported: the measurement `budgets.used`, besides what every unit reports |
| `k17.privacy.v1`, `k17.events.v1` | – | called and followed through [go-privacy](../../libs/go-privacy/README.md): requests of people, their confirmation, and legal holds |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K17, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. K02, K03, K13 and K17 are stand-ins. The tests of the ledger set its clock, so midnight, the end of a month and the changes of the clock in spring and autumn are among them.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of data requests ([go-privacy](../../libs/go-privacy/README.md)), all with the prefix `MYCELVION_K16_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K16_TIME_ZONE` | `UTC` | Time zone in which days, weeks and months begin, e.g. `Europe/Tallinn`. After a change, running periods begin anew at the boundaries of the new zone |
| `MYCELVION_K16_REPORT_PEOPLE` | 5 | How many people have to be behind a figure of a group or an agent before others see it; at least 3 |
| `MYCELVION_K16_FACTS_ADDRESS` | `K02_ADDRESS` | Address of K02's directory, if the installation runs it apart |

K16 needs at least 2 connections to its database (`MYCELVION_K16_DATABASE_CONNECTIONS`, default 10): limit checks, which wait for K13, take at most half of them.

## Operations

Health as in every unit. Four notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `evidence of budgets` | K13 does not take the entries about exhausted budgets. They follow as soon as it does |
| `events of budgets` | The event transport does not take events. They follow later, in their order |
| `data requests` | Requests of people wait, most likely because K17 does not answer. Nothing is erased before it does, but every request has a due date |
| `end of retention` | Records are older than they may be, because K17 does not say whether a legal hold keeps them, or the database does not delete them. K16 tries again every minute |

`mycelvion.k16.budgets.used` says every five seconds how much of the budgets of the areas is used in the running period, from 0 to 1 and beyond, by area and by kind and period, e.g. `hard-month`. K15 warns at 0.9. A budget that was deleted is reported with 0. Budgets of groups, agents and people are not measured.

What the callers get when something is missing:

| Missing | Effect |
|---|---|
| K02 | Reservations halt in areas that have a budget for a group, after at most 10 seconds; elsewhere nothing changes |
| K03 | Administration and reports halt. Everybody can still see their own budgets; reservations and limit checks continue |
| K13 | Reservations that fit continue. Limit checks and changes of budgets and limits halt, and so does a refusal, because it cannot be proven |
| K17 | Nothing changes for callers. Requests of people wait, and nothing about people is deleted |
| Database | Every operation answers `k16.unavailable.provider` |

A report about an area with very many records can take longer than the 30 seconds that a statement may run; it is then refused with `k16.unavailable.provider`, never cut. A shorter range helps.

A refused call learns only `k16.forbidden.budget`. Which budget it was is in the log line of the request, under its run. A denied action has an entry `k16.limit` in the evidence chain that names the limits, and under `undefined` those that the area still has to define.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so. Person, agent and area come from that token, never from the request.
- Only the component that made a reservation can commit or release it; only its person can see it, in the same area.
- Budgets and limits change only with the right `cost.manage` of K03 for the area, and every change is in the evidence chain before it takes effect.
- The database has pseudonyms, groups with a budget, task types, models, amounts and token counts. It has no names and no content of calls; recipients and targets of actions are there only as hashes. Usage records go after 13 months, reservations a week after their end.
- Only K17 gets the records of a person, and only for an access request that it has sent itself. An erasure takes every row that names the person; what the area has spent stays as sums without them.
- Nothing about the budget of a person is published or listed for others. What a group or an agent used is published and listed only when enough people are behind it, and no row of a report has fewer.
