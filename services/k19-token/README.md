# k19-token

## Purpose

Issues the single-use token without which no tool acts. Design: [HLD](../../docs/components/K19-token-service/hld.md), [LLD](../../docs/components/K19-token-service/lld.md).

The unit is a hull: identity, contracts, halts, evidence and events are real, and every operation answers `k19.unavailable.not_built` until it is built. The rules are there: what makes a decision of K11 valid, what a token says, and how it lives and ends. So is the ledger in PostgreSQL that applies them, and the comparison with the evidence chain that finds out whether the ledger has lost something; the unit does not use them yet.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k19.action-token.v1` | 0.4 | provided |
| `k19.action-token-claims.v1` | 0.4 | content of the tokens |
| `k19.events.v1` | 0.2 | published |
| `k11.decision.v1` | 0.1 | signed decision of K11, verified without calling K11 |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory, with Docker: the tests of the ledger start PostgreSQL in a container. One test runs the unit against stand-ins of the trust kernel and checks every operation of its contracts.

What must never happen is tested in four ways: the rules with generated sequences of requests, uses and revocations; the ledger with two instances that use the same tokens at the same moment; the same while the connections to the database break; and a ledger that is set back to every step of a generated history.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K19_`.

## Operations

Health as in every unit. One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- The unit keeps no data.
