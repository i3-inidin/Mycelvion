# k12-experience

## Purpose

Records what runs have shown and gives back what helps with a task. Design: [HLD](../../docs/components/K12-learning-loop/hld.md), [LLD](../../docs/components/K12-learning-loop/lld.md).

Built so far: run records of the components, and the feedback of a person about the result of their own run. Every other operation answers `k12.unavailable.not_built`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k12.experience.v1` | 0.5 | provided: `recordRun`, `addFeedback` |
| `k12.events.v1` | 0.2 | published |
| `k02.identity.v1`, `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K13, K18, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL in a container. K02, K13 and K18 are stand-ins. One test checks every operation of the contracts. The speed that LLD 5 promises is measured as well, but only without the race detector (`-race`), which makes everything several times slower; CI always uses it. Measured once on a CI runner, with all stand-ins on the same machine: 345 runs a second (promised: 200).

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K12_`.

## Operations

Health as in every unit. One log line per request, without content. One notice in the health report needs an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `hash keys` | K18 does not answer. Runs are still recorded for people whom the unit knows already |

What the callers get when something is missing:

| Missing | Effect |
|---|---|
| K13 | Nothing is recorded: `k12.halted.evidence` |
| K18 | The first record of an area or of a person in a year, and a correction, are refused: `k12.halted.keys`. Everything else goes on |
| Database | Every operation answers `k12.unavailable.provider` |

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- Person, agent and area come from the token, never from the request. The sender of a record is the component in the certificate, and what it can say about a run is fixed for each component.
- The database has keyed hashes instead of people, and what a person writes is sealed by K18. A run record has codes and references, never content.
- Only the person themself can give feedback, and only about their own run. Nobody learns whether there is a run of somebody else.
