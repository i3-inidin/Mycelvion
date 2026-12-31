# k01-voice

## Purpose

Answers calls that a telephony provider hands over, as conversations with front agents. Design: [HLD](../../docs/components/K01-access/hld.md), [LLD part 3](../../docs/components/K01-access/lld-voice.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k01.unavailable.not_built` until it is built. So does `/voice/v1/calls`, where the adapters of telephony providers will open their connections. Whom the unit will call, and what for, is in LLD part 3, 2.1.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k01.voice-lines.v1` | 0.3 | provided, for `k01` only |
| `k01.voice.v1` | 0.2 | provided, for the adapters `k01-voice-<family>` |
| `k06.runtime.v1`, `k10.model.v1` | – | to be called: end of a session, speech |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory; no containers. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts; the others check who may administer lines and what an adapter gets.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K01_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The only token of an employee that the unit takes is that of an administrator of lines, and only from `k01`. `k01-front`, the adapters and all other components are refused, whatever they show.
- Nobody outside the installation reaches the unit; it has no outer door.
- The unit keeps no data.
