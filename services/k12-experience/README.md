# k12-experience

## Purpose

Records what runs have shown and gives back what helps with a task. Design: [HLD](../../docs/components/K12-learning-loop/hld.md), [LLD](../../docs/components/K12-learning-loop/lld.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k12.unavailable.not_built` until it is built. The rules and the tables of run records are there, but nothing uses them yet.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k12.experience.v1` | 0.5 | provided |
| `k12.events.v1` | 0.2 | published |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL in a container. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K12_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data.
