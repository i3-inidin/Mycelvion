# k10-gateway

## Purpose

Sends every model call to a model that is allowed for its data class, within the budget. Design: [HLD](../../docs/components/K10-model-gateway/hld.md), [LLD](../../docs/components/K10-model-gateway/lld.md).

Built so far is the catalogue: providers, models with their quality results, and the routing rules of the areas. No model is called yet.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k10.model.v1` | 0.4 | provided: the catalogue under `/v1/admin` and `recordQuality`; every other operation answers `k10.unavailable.not_built` |
| `k10.events.v1` | 0.2 | published: `k10.provider.changed`, `k10.model.changed`, `k10.model.quality` |
| `k03.decision.v1` | 0.5 | called for the right `model.manage`, with [go-trust](../../libs/go-trust/README.md) |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md).

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K10_`.

Providers, models and rules are not settings. A person with the right `model.manage` enters them through K01 (LLD 5.1).

## Operations

Health as in every unit. One log line per request, without content. The notice `events of the catalogue` in the health report says since when events wait because the event transport does not take them; the change itself is in effect.

## Security notes

- A change of the catalogue takes effect only with its entry in the evidence chain. If the transaction fails after the entry was written, the entry stands for a change without effect, and its revision comes a second time.
- An entry in the catalogue lets nothing through by itself: K04 has to admit the model, and K03 decides about each call.
- Nothing is ever deleted, because evidence refers to it.
- The database holds no personal data except the pseudonyms in rules for one person, and no credential.
