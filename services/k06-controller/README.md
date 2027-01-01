# k06-controller

## Purpose

Starts, limits and ends the sessions of agents and their triggers. Design: [HLD](../../docs/components/K06-agent-runtime/hld.md), [LLD](../../docs/components/K06-agent-runtime/lld.md).

Identity, contracts, halts, evidence, events and the operator features are real. So are the beginning, the end and the transcript of the tests that K08 orders (LLD 3.1). What an agent does in them is there as well, with the calls of K08, K10 and K11, but the unit `k06-proxy` that will let an agent do it is not built yet. Every other operation answers `k06.unavailable.not_built`. A session of a front agent is refused before that while `front.agents` is off in its area.

**No agent runs yet.** Nobody has decided which runtime makes the sandboxes (LLD 1.1). As long as the unit has none, a test answers `k06.unavailable.not_built` as well. There is no sandbox that only pretends to be one, except in the tests of this unit.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k06.runtime.v1` | 0.10 | provided |
| `k06.events.v1` | 0.4 | published |
| `k04.manifest.v1` | 0.3 | says whether a definition is one of an agent |
| `k18.features.v1`, `k18.events.v1` | – | called and watched through [go-features](../../libs/go-features/README.md): `front.agents` |
| `k08.builder.v1`, `k10.model.v1`, `k11.action.v1` | 0.11, 0.7, 0.16 | for the steps of agents under test; this unit itself calls none of them |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13, K14, K18 and a PostgreSQL database of its own. K02 has to know the unit `k06-proxy` as a component that may ask models on its own account, for the tests of agents: service `k06-proxy` with the scope `read:model` in the area for tests. This unit here asks no model and needs no such entry. Without the feature switches of K18 it runs with every operator feature off.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL in a container. They run the unit against stand-ins of the trust kernel and of the feature switches. One checks every operation of its contracts. The runtime of the sandboxes is one of the tests, whose sandboxes exist only as names ([`stage_test.go`](src/stage_test.go)). The steps of an agent are tested without the unit, against a world in memory ([`world_test.go`](src/domain/cases/world_test.go)) and against stand-ins of K08, K10 and K11.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of the operator features ([go-features](../../libs/go-features/README.md)), all with the prefix `MYCELVION_K06_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K06_TESTS_AT_ONCE` | 4 | How many tests of agents run at the same time, for all instances together (1 to 100) |
| `MYCELVION_K06_SANDBOXES` | 20 | How many sandboxes the installation has (1 to 10,000). A test begins only while fewer sessions of any kind run, so tests wait behind all others |
| `MYCELVION_K06_TEST_COST_CENTS` | 100 | The most that the model calls of one test may cost (1 to 100,000). Nobody has reserved money for them at K16 |

All instances need the same numbers.

## Operations

Health as in every unit. One log line per request, without content. The notice `features` means that the unit does not know which operator features are on, and treats all as off.

| What does not answer | What the unit does |
|---|---|
| Runtime of the sandboxes | A test answers `k06.unavailable.sandbox`, also when the order comes again with the same key. Sandboxes that have to go wait, and the health report has the notice `ends of sessions` after a minute |
| K13 | No test begins: `k06.halted.evidence`. Entries about tests that have ended wait in the database; the health report has the notice `evidence of sessions` |
| K14, or something is halted | Tests end as `killed` within about a second, and none begins. K08 can still fetch and stop tests |
| K18 | No test begins, because its order cannot be sealed |
| Database | Everything answers `halted.provider`, and the unit is not ready |

Each second the unit ends tests whose time is over, and deletes the sandboxes of sessions that have ended. Each minute it deletes tests that ended more than a day ago, and sandboxes that no session needs.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- Only K08 starts, reads and stops tests, and only for the purpose `system.agent-test`. Every other session is "not found" there.
- The database has the definition of an agent under test in the clear, because it says what the agent is and nothing about people. The order with the case is sealed with a data key of the purpose `k06.data`, although it has only invented data.
- A sandbox counts only if its runtime enforces all demands of LLD 1.1. Its ticket opens the session once; the database has the hash of it.
