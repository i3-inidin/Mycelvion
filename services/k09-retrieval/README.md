# k09-retrieval

## Purpose

Finds passages, originals and availability; every hit has its own decision. Design: [HLD](../../docs/components/K09-knowledge-layer/hld.md), [LLD](../../docs/components/K09-knowledge-layer/lld.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k09.unavailable.not_built` until it is built.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.retrieval.v1` | 0.12 | provided |
| `k09.availability.v1` | 0.2 | provided |
| `k09.events.v1` | 0.1 | published |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory; no containers. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K09_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data.
