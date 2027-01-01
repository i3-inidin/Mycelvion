# k07-workflow

## Purpose

Runs admitted workflows with their steps, tasks for people and hooks. Design: [HLD](../../docs/components/K07-workflows-apps/hld.md), [LLD](../../docs/components/K07-workflows-apps/lld.md).

People register definitions, which are checked here and kept and admitted in K04 (`registerDefinition`), and see which ones they may start (`listDefinitions`). Every other operation answers `k07.unavailable.not_built` until it is built: there are no runs yet, and nothing uses the connection with the engine. `startRun` and the operations on tasks are among them, although the rules for inputs, messages and tasks exist (`src/domain/definition`, `src/domain/task`): nothing calls them until it is decided where a run keeps its state (K07 LLD 9).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k07.workflow.v1` | 0.6 | provided |
| `k07.events.v1` | 0.2 | published |
| `k07.definition.v1` | 0.2 | read: what a definition may say |
| `k04.registry.v1` | 0.11 | called: entries, versions and admissions of definitions |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K03, K04, K13, K14 and its engine [k07-temporal](../k07-temporal/README.md).

## Test

`go test ./...` in this directory; the tests start the engine in a container with Docker, in the version that `k07-temporal` names (`src/adapters/engine/enginetest`). The tests of the unit run it against stand-ins of the trust kernel and of K04; one of them checks every operation of its contracts.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K07_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K07_K04_ADDRESS` | – | https address of K04 |
| `MYCELVION_K07_K07_TEMPORAL_ADDRESS` | – | https address of the engine's companion |

## Operations

Health as in every unit. One log line per request, without content.

K04 has to take workflows: `MYCELVION_K04_KINDS` must name the kind `workflow`. Otherwise registering one ends with `k07.invalid.request`, with the words of K04. Its default is `agent,model`, the test stand sets it (`tools/stand`), and the package does not yet. Without K03 or K04 both operations answer `k07.halted.provider`.

An admitted workflow that does not pass the checks of K07 can only have come into K04 past it. Nobody is offered it, and the log says once why (`an admitted workflow does not pass the checks`), with entry, version and places. The author registers a corrected version.

The unit waits for its engine when it starts. Later an outage of the engine is the notice `engine` in the health report: the unit goes on, and the runs wait until the engine is back. Why a run cannot go on stands in the log (`a run cannot go on now`); the engine lets it try again after a second, and later at least every minute.

A loop that waits in the engine goes on with the new version of the unit. So the loop in `src/adapters/engine/loop.go` keeps its name only as long as it asks the engine for the same things in the same order; otherwise it gets a new name, and the old one stays beside it.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- What changes something in K04 happens with the rights of the caller, never with those of the unit. On its own account the unit only asks what is admitted.
- The unit keeps no data; definitions are only in its memory. The engine gets the identifiers of runs and the times at which they go on, nothing else.
