# k11-action

## Purpose

Takes every action from its declaration through decision and approval to its receipt. Design: [HLD](../../docs/components/K11-action-gateway/hld.md), [LLD](../../docs/components/K11-action-gateway/lld.md).

Every operation answers `k11.unavailable.not_built` until it is built; identity, contracts, halts, evidence and events are real. What exists already is in `src/domain` and `src/adapters`, and in `src/config` the reader of the configuration:

| Package | Task |
|---|---|
| `actiontype` | The types of actions and the one form of their parameters, with its hashes (LLD 2) |
| `installation` | What is connected: targets, tools and the domains of the organisation (LLD 2.5) |
| `declaration` | What K11 decides about an action, in which order it asks whom, for which attempt of a plan step, and when an attempt is used up (LLD 3.1 and 3.5) |
| `referral` | Actions that wait for a person: what a confirmation is bound to and how long it counts (LLD 3.4) |
| `detect` | What the content of an action contains, as numbers and codes: account numbers, recipients, amounts and personal data (LLD 3.2) |
| `rulebook` | The rules: what the module of one may do, its tests, how the rules in force become one decision, and those of the product in `shipped` (LLD 3.2) |
| `adapters/postgres` | Attempts, declarations and referrals in the unit's own database (LLD 6.2) |
| `adapters/journal` | The events about them and the entries about what ends without a call, sent after the change they belong to |
| `adapters/upkeep` | Ends attempts and referrals whose time is over (LLD 3.5), and deletes what is older than 30 days (6.2) |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k11.action.v1` | 0.8 | provided |
| `k11.events.v1` | 0.6 | published |
| `k11.action-types.v1` | 0.6 | embedded; the types of actions of the product |
| `k11.configuration.v1` | 0.1 | embedded; what the operator connects with K11 |
| `k11.rulebook.v1` | 0.2 | provided and embedded; what a module may call and what it sees |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory. The tests of the database start PostgreSQL in a container. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts. The normal form of parameters has to pass the corpus [`k11-parameter-corpus.yaml`](../../contracts/k11-parameter-corpus.yaml), and the detectors have to pass [`k11-detector-corpus.yaml`](../../contracts/k11-detector-corpus.yaml). K20 passes both with implementations of its own.

Whoever changes a rule in `src/domain/rulebook/shipped` adds the hash of its new version to the end of its list in `versions.json`; the test says which hash it is.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K11_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data yet, because nothing uses its database. What will be in it and what of it is encrypted: LLD 6.2.
- Rules are programs that people of the organisation write. They run in the evaluator of OPA with the functions the contract lists; it has no others for them, and none of these reaches out of the program. Each rule has 250 ms.
