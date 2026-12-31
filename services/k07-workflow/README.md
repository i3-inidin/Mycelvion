# k07-workflow

## Purpose

Runs admitted workflows with their steps, tasks for people and hooks. Design: [HLD](../../docs/components/K07-workflows-apps/hld.md), [LLD](../../docs/components/K07-workflows-apps/lld.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k07.unavailable.not_built` until it is built. The connection with the engine and the reader of definitions, which also checks their expressions, are there, but no operation uses them yet.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k07.workflow.v1` | 0.4 | provided |
| `k07.events.v1` | 0.2 | published |
| `k07.definition.v1` | 0.2 | read: what a definition may say |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13, K14 and its engine [k07-temporal](../k07-temporal/README.md).

## Test

`go test ./...` in this directory; the tests start the engine in a container with Docker, in the version that `k07-temporal` names (`src/adapters/engine/enginetest`). One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K07_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K07_K07_TEMPORAL_ADDRESS` | – | https address of the engine's companion |

## Operations

Health as in every unit. One log line per request, without content.

The unit waits for its engine when it starts. Later an outage of the engine is the notice `engine` in the health report: the unit goes on, and the runs wait until the engine is back. Why a run cannot go on stands in the log (`a run cannot go on now`); the engine lets it try again after a second, and later at least every minute.

A loop that waits in the engine goes on with the new version of the unit. So the loop in `src/adapters/engine/loop.go` keeps its name only as long as it asks the engine for the same things in the same order; otherwise it gets a new name, and the old one stays beside it.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data. The engine gets the identifiers of runs and the times at which they go on, nothing else.
