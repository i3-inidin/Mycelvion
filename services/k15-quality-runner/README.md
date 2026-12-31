# k15-quality-runner

## Purpose

Runs the test sets and reports the quality of answers and agents. Design: [HLD](../../docs/components/K15-observability-quality/hld.md), [LLD](../../docs/components/K15-observability-quality/lld.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k15.unavailable.not_built` until it is built. The packages below are its inside, which no operation uses yet.

| Package | What it does |
|---|---|
| `src/domain/testsets` | What a test set asks and expects, and which test sets cannot work |
| `src/domain/judging` | The rules by which an answer is judged, the results of a run, targets and regressions |
| `src/domain/running` | When a run is due, and how it goes: question after question, then the evidence chain, then the results |
| `src/config` | The configuration of the installation: test sets, the time of the night, the day of the launch |
| `src/adapters/assistant` | Questions to K05, the way K01 asks them for a person |
| `src/adapters/proofs` | Which entries of the evidence chain cannot be proven with a signed checkpoint |
| `tests/standin` | Stand-ins for the components that the runner asks, for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k15.quality.v1` | 0.3 | provided |
| `k15.events.v1` | 0.3 | published |
| `k15.configuration.v1` | 0.1 | read when the unit starts |
| `k05.assistant.v1` | 0.6 | called: a conversation, a question and its answer, the deletion of the conversation |
| `k13.checkpoints.v1` | 0.3 | called: the last checkpoint |
| `k13.evidence.v1` | 0.6 | called: inclusion proofs |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory; no containers. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts. The stand-in for K05 keeps its contract and answers what a test wants. It has no model and says nothing about how good one is. The stand-in for K13 has a real tree with real signatures. The tests of the runs work in an artificial time, in which a night takes a moment. `tests/configuration.json` is the configuration of the test installation, with a small test set about a company that does not exist.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K15_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data.
