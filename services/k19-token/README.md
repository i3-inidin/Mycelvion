# k19-token

## Purpose

Issues the single-use token without which no tool acts. Design: [HLD](../../docs/components/K19-token-service/hld.md), [LLD](../../docs/components/K19-token-service/lld.md).

K11 gets a token for its signed decision when K03, K16, the ledger, K13 and K18 agree, each asked by K19 itself. Right before it executes, it uses the token up, which works once. Tokens can be seen and revoked: by K11 when a declaration has ended, by K14 because of a halt. They also end when K02 or K18 announces the end of something they depend on: a delegation, a runtime, a plan, an identity or a key. At every start, and when K18 announces a restore, the unit finds out whether its ledger has lost something, and ends all tokens then.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k19.action-token.v1` | 0.4 | provided |
| `k19.action-token-claims.v1` | 0.4 | content of the tokens |
| `k19.events.v1` | 0.2 | published |
| `k02.events.v1`, `k18.events.v1` | 0.2, 0.4 | followed: what ends tokens |
| `k11.decision.v1` | 0.1 | signed decision of K11, verified without calling K11 |
| `k16.budget.v1` | 0.3 | the reservation behind the decision |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K03, K13, K14, K16, K18, a PostgreSQL database and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers, and the unit runs against stand-ins of the trust kernel. One test checks every operation of its contracts.

What must never happen is tested in four ways: the rules with generated sequences of requests, uses and revocations; the ledger with two instances that use the same tokens at the same moment; the same while the connections to the database break; and a ledger that is set back to every step of a generated history.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K19_`, and one of its own:

| Setting | Meaning |
|---|---|
| `K16_ADDRESS` | Where K16 answers |

## Operations

Health as in every unit. One log line per request, without content.

**Start.** Before an instance answers anything, it compares its ledger with the entries of K19 in K13. Until then it is not ready, the health report names `ledger` with the reason, and every operation answers `k19.halted.evidence`, or `k19.halted.provider` if the database is the reason. It tries again every two seconds. The log line `a new epoch has begun` is normal at the first start, after a restore, and once after an update from a release that did not know the epoch of the evidence chain, if the chain has begun a new one before. At any other time the database or the evidence chain has lost something. Look first whether the chain has begun a new epoch (`health` of `k13-acceptor`), and if not, in the database. Every token from before is over then.

**Restore.** Every instance has to start again after its database was put back, before the installation is released ([Restore from a backup](../../docs/operations/restore.md)). At the start the unit begins a new epoch if the ledger lacks something that is proven, or if the evidence chain has begun a new epoch itself. The design also has an announcement of K18, which nobody sends yet.

Three notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `evidence of tokens` | K13 does not take the entries about tokens. Revocations hold all the same; their entries follow as soon as it does |
| `events of tokens` | The event transport does not take events, so verifiers do not hear of revocations. They follow later, in their order; a verifier that starts reads the list |
| `events` | The unit does not hear from K02 or K18, or cannot handle one of their events. Until then no token ends because a delegation, runtime, plan or key has ended. Halts hold all the same, and K11 checks the access token again when it executes |

Once the ledger is compared, revoking and reading need only the database and work during a halt. Without the database every operation answers `k19.halted.provider`.

Every ten minutes an instance deletes tokens that ended more than a day ago, and revocations older than an hour. If that fails, the log says `old tokens cannot be deleted`, and the next try does it.

A request for a token fails with the first of its neighbours that does not agree or does not answer. The code says which kind (`k19.halted.evidence` K13, `k19.halted.keys` K18, `k19.halted.provider` K02, K03, K16 or the database), and `origin` in the log names the component. Nothing has to be cleaned up: K11 sends the same request with the same `Idempotency-Key` again, as long as its decision counts.

If K13 does not confirm the use of a token, the token is used up, K11 gets a halt and executes nothing. The entry follows by itself; the plan step needs its second attempt. Many answers `k19.conflict.token_state` or `k19.conflict.mismatch` point to a fault in K11 or to an attack; the entries `h.token.consumed` say which tokens it was.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K19 does not believe K11 that others have agreed. It asks K03 and K16 itself, for the person and the agent behind the plan step, so a decision of K11 alone gives no token.
- A signed token is never stored and never logged. Its key is only in K18.
- K11 and K14 can only revoke with their own reason, so the evidence chain never says that one has done what the other did.
- The database has what tokens say, with pseudonyms, hashes, and names of tools and targets. It has no token and no parameters.
