# rust-jose-pq

## Purpose

Post-quantum JWS for Rust: verification of compact JWS with ML-DSA-65 (access tokens, proofs of possession), JSON Web Keys and key sets, and the dual `SignatureSet` of [`common.yaml`](../../contracts/common.yaml) for everything verified longer than a year ([guideline 7.3](../../docs/guidelines/07-post-quantum-cryptography.md), [K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 4.2 and 4.11). It is the counterpart of [`go-jose-pq`](../go-jose-pq/README.md). Consumers: `rust-service`, K18.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` (`Signature`, `SignatureSet`) | 0.4 | implemented |
| `k18.verification-keys.v1` (JWK set) | 0.4 | implemented and read |

## Run locally

Not a program.

## Test

`cargo test` in this directory; no containers. The example of RFC 9964 comes from the test data of `go-jose-pq`; all other keys are made during the test.

## Configuration

None.

## Operations

None.

## Security notes

- No cryptography of its own: signatures and hashes come from `aws-lc-rs`.
- A verifier states type, algorithms and keys. The header of a message only selects among the accepted keys.
- `SignatureSet::verify` needs one classical **and** one post-quantum signature; one alone is refused.
- The crate signs nothing. `Draft` and `SetDraft` return the bytes to sign and take the signature, so that keys stay where they are: in the key store, or in the test that made them.
