# rust-mldsa-mu

## Purpose

Signs the external message representative μ of ML-DSA-65 (FIPS 204) in Rust, so that K18 can sign without seeing the content ([K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 4.2 and 4.11). `aws-lc-rs` signs only whole messages; AWS-LC below it signs μ. This crate is the thin call in between. Consumers: `services/k18-keys` (keys wrapped by `k18.pq-wrap` and the store `test`), `tools/pqc-compat`.

## Contracts

None.

## Run locally

Not a program.

## Test

`cargo test` in this directory; no containers. The exchange with Go is tested in `tools/pqc-compat`.

## Configuration

None.

## Operations

None.

## Security notes

- The only crate in this repository that may contain `unsafe` code (ADR-0041, guideline 5.1). Every block says why it is sound; everything else belongs elsewhere.
- No cryptography of its own: key expansion, signature and SHAKE256 are AWS-LC's, in the version that `aws-lc-rs` links.
- The expanded private key exists only during one call, and AWS-LC clears it. The caller keeps and clears the seed.
- A signature over μ says nothing about what μ stands for. Only K18's checks of caller, purpose and journal decide whether it is made.
- Remove this crate when `aws-lc-rs` offers signatures over μ.
