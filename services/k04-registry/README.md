# k04-registry

## Purpose

Keeps agents, skills, tools and workflows with their versions, tests and admissions per area. Design: [HLD](../../docs/components/K04-registry-marketplace/hld.md), [LLD](../../docs/components/K04-registry-marketplace/lld.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k04.unavailable.not_built` until it is built.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k04.registry.v1` | 0.4 | provided |
| `k04.events.v1` | 0.1 | published |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory; no containers. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K04_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data.
