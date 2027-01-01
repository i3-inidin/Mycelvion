# k06-controller

## Purpose

Starts, limits and ends the sessions of agents and their triggers. Design: [HLD](../../docs/components/K06-agent-runtime/hld.md), [LLD](../../docs/components/K06-agent-runtime/lld.md).

The unit is a hull: identity, contracts, halts, evidence, events and the operator features are real, and every operation answers `k06.unavailable.not_built` until it is built. A session of a front agent is refused before that while `front.agents` is off in its area.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k06.runtime.v1` | 0.10 | provided |
| `k06.events.v1` | 0.4 | published |
| `k18.features.v1`, `k18.events.v1` | – | called and watched through [go-features](../../libs/go-features/README.md): `front.agents` |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14. Without the feature switches of K18 it runs with every operator feature off.

## Test

`go test ./...` in this directory; no containers. The tests run the unit against stand-ins of the trust kernel and of the feature switches. One checks every operation of its contracts.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of the operator features ([go-features](../../libs/go-features/README.md)), with the prefix `MYCELVION_K06_`.

## Operations

Health as in every unit. One log line per request, without content. The notice `features` means that the unit does not know which operator features are on, and treats all as off.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data.
