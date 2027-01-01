# go-checkpoint

## Purpose

The checkpoints of the evidence chain: signed notes in the form of C2SP [`tlog-checkpoint`](https://c2sp.org/tlog-checkpoint) that say which root the tree has at a size, and what they prove about entries and about each other; and the time stamps by which an authority outside of the installation says when a checkpoint existed ([K13 LLD 4](../../docs/components/K13-evidence-chain/lld.md)). Owner: K13. Consumers: `k13-checkpoint`, which signs checkpoints and gets time stamps, `k13-verifier`, which checks both outside of an installation, and `k17-privacy`, which checks the proofs that go into its proof packages.

| Package | What it does |
|---|---|
| `checkpoint` | Signs notes, opens them, and checks proofs against them |
| `checkpointtest` | Signs notes in tests with keys that exist only there, and grows a tree that gives proofs |
| `timestamp` | Asks for time stamps (RFC 3161) and checks them against the authorities the reader trusts |
| `timestamptest` | Plays an authority in tests, with a certificate that exists only there: `New` for a test, `Template` and `With` for a program that plays the world around an installation and has an authority for certificates of its own |

## Contracts

| Contract | Version | Role |
|---|---|---|
| [`k13.checkpoints.v1`](../../contracts/k13-checkpoints.openapi.yaml) (`Checkpoint.note`) | 0.3 | the form of the note |
| [`k13.evidence.v1`](../../contracts/k13-evidence.openapi.yaml) (`Proof`) | 0.6 | the hashes of a proof |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. All keys are made during the test. The command `openssl` must be there: it answers a question of ours, and checks an answer of the authority of the tests, so the package `timestamp` does not only agree with itself.

## Configuration

None.

## Operations

None.

## Security notes

- No cryptography of its own: signatures come from K18 through [go-jose-pq](../go-jose-pq/README.md), notes are written and read by `golang.org/x/mod/sumdb/note`, proofs are calculated by `github.com/transparency-dev/merkle`.
- A checkpoint counts only with a valid signature of each kind, Ed25519 **and** ML-DSA-65, by keys the reader names. Signatures by others are ignored; a wrong one under a trusted key refuses the note.
- **A locked key proves nothing by itself**, because whoever stole it can sign with it. `OpenPast` opens such a checkpoint and names the locked keys. It may show that a tree is wrong; whoever wants to go on from it calls `Opened.Confirm` first, and K18 says from its journal whether it has made the signatures. Only K13 can ask that; all others use `OpenWith`.
- C2SP has no type of signature for ML-DSA-65. Ours is `0xff` followed by `github.com/i3-inidin/Mycelvion/ml-dsa-65`; the signature is over the text of the note, as with Ed25519. Tools that know only Ed25519 can still check the first signature.
- A text counts only in the one form it can have, so no two notes say the same in different words.
- `timestamp` reads the messages with `encoding/asn1` and leaves hashes, signatures and chains of certificates to the standard library. What a time stamp has to fulfil stands in K13 LLD 4.2. Of the text an authority gets only the hash.
- Which authorities count is the word of the reader. Nothing here knows the trusted lists of the EU, and nothing asks whether a certificate was revoked.
