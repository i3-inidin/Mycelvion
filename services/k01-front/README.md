# k01-front

## Purpose

Lets people and agents from outside the organisation ask front agents, without an account and without a token of the platform. Design: [HLD](../../docs/components/K01-access/hld.md), [LLD part 2](../../docs/components/K01-access/lld-external.md).

The unit is a hull: identity, both doors, contracts, halts, evidence, events and the operator features are real. Every operation answers `k01.unavailable.not_offered` as long as the operator has not switched on `front.agents`, and `k01.unavailable.not_built` after that, until it is built. Whom the unit will call, and what for, is in LLD part 2, 2.1.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k01.external.v1` | 0.4 | provided at the outer door |
| `k01.verification.v1` | 0.1 | provided at the outer door |
| `k06.runtime.v1`, `k07.workflow.v1`, `k09.retrieval.v1` | – | to be called: conversation, hand-over, verification |
| `k18.features.v1`, `k18.events.v1` | – | called and watched through [go-features](../../libs/go-features/README.md): `front.agents` |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14. Without the feature switches of K18 it offers nothing.

## Test

`go test ./...` in this directory; no containers. The tests run the unit against stand-ins of the trust kernel and of the feature switches, and call every operation at its outer door.

## Configuration

| Setting | Meaning | Default |
|---|---|---|
| `MYCELVION_K01_AREA` | The area in which the front agents live | `front` |

Also the settings of every unit with an outer door ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of the operator features ([go-features](../../libs/go-features/README.md)), with the prefix `MYCELVION_K01_`.

## Operations

Health as in every unit. One log line per request, without content and without the address of the caller. The notice `features` means that the unit does not know what is switched on, and offers nothing.

## Security notes

- Whoever calls is a stranger, and nothing they show changes that yet. There are no accounts.
- An access token or a DPoP proof is refused and never read, also that of an employee.
- Nobody gets a run, and so an entry in the evidence chain, while nothing is offered. After that at most 16 calls are answered at a time.
- Errors leave without their origin, and no answer may be cached or shown in a frame.
- No component calls the unit: its inner door has only its health.
- The unit keeps no data.
