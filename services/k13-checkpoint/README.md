# k13-checkpoint

## Purpose

Signs the tree of the evidence chain while it grows, so that nobody can change or remove an entry afterwards without contradicting a checkpoint ([K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 4.1). It believes neither the log nor its own register: a tree is signed only after a proof that it contains the last one that was signed, and that one counts only with its signatures.

| Package | Task |
|---|---|
| `src/domain/checkpoints` | When a tree is signed, what it is compared with before, and what a contradiction leads to |
| `src/adapters/acceptor` | Tree and proofs, from `k13-acceptor` |
| `src/adapters/vault` | The keys for checkpoints in K18 |
| `src/adapters/register` | What was signed, in PostgreSQL |
| `src/api` | The operations of the contract |

The notes themselves are written and checked by [go-checkpoint](../../libs/go-checkpoint/README.md), which `k13-verifier` uses as well.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.checkpoints.v1` | 0.1 | provided; time stamps are not fetched yet, so the fields about them are absent |
| `k13.evidence.v1` | 0.5 | called: `treeHead`, `consistencyProof`, and `writeEntry` for refused calls |
| `k13.events.v1` | 0.2 | published: `k13.checkpoint.created` and `k13.halted` |
| `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) to sign with the purpose `k13.checkpoint` |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22 and a PostgreSQL database of its own. It starts and answers without `k13-acceptor`, K18 and the event transport, and signs as soon as the first two answer.

## Test

`go test ./...` in this directory. The tests of the register and of the whole unit start PostgreSQL and NATS in containers and need Docker. The tests of the signer run it with a clock of their own over a real tree and change the log, the register or both.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of its database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K13_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K13_K13_ADDRESS` | – | Address of `k13-acceptor` |
| `MYCELVION_K13_K18_ADDRESS` | – | Address of K18 |

Others reach this unit through a setting `K13_CHECKPOINT_ADDRESS` of their own; the name in its certificate is `k13-checkpoint`.

## Operations

The unit is ready when its database answers. It looks at the tree every 5 seconds and signs one that has grown when the last checkpoint is a minute old or 10,000 entries are new. A look that takes longer than 8 seconds has failed; the next one starts from the beginning.

How the signing goes is in `health` of the contract, and as a notice in the readiness report when it does not go on:

| State | What happened | What to do |
|---|---|---|
| `ready` | Every tree that has grown gets its checkpoint | Nothing |
| `delayed` | `k13-acceptor`, K18 or the database did not answer, or K18 does not publish the key of the last checkpoint | Look at the one the notice names. Entries are still taken; signing goes on by itself |
| `halted` | The tree does not contain the last checkpoint, or that checkpoint was changed | An incident. K14 has stopped the installation. Keep volume, databases and logs as they are and find out what was changed; after a restore follow LLD 6.1 |

A halt ends by itself only when the comparison is right again, for example after the right volume was put back. Nobody can acknowledge it away.

An event that could not be sent is not sent later. K14 hears of a halt again every 5 seconds.

The register has one row for each checkpoint, at most half a million a year with 5 KB each. Nothing is deleted. Back up this database apart from that of the acceptor: whoever restores both together loses the comparison between them. Two instances may run at the same time, for example during an update; the register takes only one successor of each checkpoint.

## Security notes

- Checkpoints hold only hashes, so everybody may read them without a certificate.
- The private keys never leave K18. The unit checks both signatures against the keys K18 publishes before it keeps a note.
- Whoever can change the log and this database, but has no key of K18, is found at the next checkpoint at the latest. Whoever can use the keys as well is found only from outside, through time stamps and the witness.
- With an empty register the unit signs the tree as it is, and writes a warning to its log if the tree has 10,000 entries or more. A lost register looks like a new installation from inside.
- Refused calls are recorded as `system.refused` through the acceptor. If that fails, the caller gets a halt instead of the refusal.
