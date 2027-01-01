# k11-adapter-rest

## Purpose

Carries decided actions to tools with a REST interface and holds their credentials. Design: [HLD](../../docs/components/K11-action-gateway/hld.md), [LLD](../../docs/components/K11-action-gateway/lld.md) 4.1.

The unit is a hull: identity, contracts, halts and evidence are real, and every operation answers `k11.unavailable.not_built`. Its domain is there and tested: it turns an action into one request of the tool, by the routes of the guardian before the tool, and says what an answer means.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k11.tool.v1` | 0.3 | provided, for `k11` only |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory, in CI and without containers. No real tool is ever called.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)) and of the trust kernel ([go-trust](../../libs/go-trust/README.md)), with the prefix `MYCELVION_K11_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- Only the gateway `k11-action` can call the unit, with its certificate.
- The unit keeps no data and has no credentials yet.
