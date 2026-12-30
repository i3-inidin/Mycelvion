# go-checkpoint

## Purpose

The checkpoints of the evidence chain: signed notes in the form of C2SP [`tlog-checkpoint`](https://c2sp.org/tlog-checkpoint) that say which root the tree has at a size, and what they prove about entries and about each other ([K13 LLD 4.1](../../docs/components/K13-evidence-chain/lld.md)). Owner: K13. Consumers: `k13-checkpoint`, which signs them, and `k13-verifier`, which checks them outside of an installation.

| Package | What it does |
|---|---|
| `checkpoint` | Signs notes, opens them, and checks proofs against them |
| `checkpointtest` | Signs notes in tests with keys that exist only there |

## Contracts

| Contract | Version | Role |
|---|---|---|
| [`k13.checkpoints.v1`](../../contracts/k13-checkpoints.openapi.yaml) (`Checkpoint.note`) | 0.1 | the form of the note |
| [`k13.evidence.v1`](../../contracts/k13-evidence.openapi.yaml) (`Proof`) | 0.5 | the hashes of a proof |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. All keys are made during the test.

## Configuration

None.

## Operations

None.

## Security notes

- No cryptography of its own: signatures come from K18 through [go-jose-pq](../go-jose-pq/README.md), notes are written and read by `golang.org/x/mod/sumdb/note`, proofs are calculated by `github.com/transparency-dev/merkle`.
- A checkpoint counts only with a valid signature of each kind, Ed25519 **and** ML-DSA-65, by keys the reader names. Signatures by others are ignored; a wrong one under a trusted key refuses the note.
- C2SP has no type of signature for ML-DSA-65. Ours is `0xff` followed by `github.com/i3-inidin/Mycelvion/ml-dsa-65`; the signature is over the text of the note, as with Ed25519. Tools that know only Ed25519 can still check the first signature.
- A text counts only in the one form it can have, so no two notes say the same in different words.
