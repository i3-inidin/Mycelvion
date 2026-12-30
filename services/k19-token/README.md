# k19-token

## Purpose

Issues the single-use token without which no tool acts. Design: [HLD](../../docs/components/K19-token-service/hld.md), [LLD](../../docs/components/K19-token-service/lld.md).

Tokens can be seen and revoked: by K11 when a declaration has ended, by K14 because of a halt. `issue` and `consume` answer `k19.unavailable.not_built` until they are built; the rules and the ledger behind them are there. At every start the unit finds out whether its ledger has lost something, and ends all tokens then.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k19.action-token.v1` | 0.4 | provided |
| `k19.action-token-claims.v1` | 0.4 | content of the tokens |
| `k19.events.v1` | 0.2 | published |
| `k11.decision.v1` | 0.1 | signed decision of K11, verified without calling K11 |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13, K14, a PostgreSQL database and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers, and the unit runs against stand-ins of the trust kernel. One test checks every operation of its contracts.

What must never happen is tested in four ways: the rules with generated sequences of requests, uses and revocations; the ledger with two instances that use the same tokens at the same moment; the same while the connections to the database break; and a ledger that is set back to every step of a generated history.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K19_`.

## Operations

Health as in every unit. One log line per request, without content.

**Start.** Before an instance answers anything, it compares its ledger with the entries of K19 in K13. Until then it is not ready, the health report names `ledger` with the reason, and every operation answers `k19.halted.evidence`, or `k19.halted.provider` if the database is the reason. It tries again every two seconds. The log line `a new epoch has begun` is normal at the first start and after a restore. At any other time it means that the database has lost something: look for the reason there. Every token from before is over then.

Two notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `evidence of tokens` | K13 does not take the entries about tokens. Revocations hold all the same; their entries follow as soon as it does |
| `events of tokens` | The event transport does not take events, so verifiers do not hear of revocations. They follow later, in their order; a verifier that starts reads the list |

Once the ledger is compared, revoking and reading need only the database and work during a halt. Without the database every operation answers `k19.halted.provider`.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K11 and K14 can only revoke with their own reason, so the evidence chain never says that one has done what the other did.
- The database has what tokens say, with pseudonyms, hashes, and names of tools and targets. It has no token and no parameters.
