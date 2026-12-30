# k18-keys

## Purpose

The key service: the only way to the keys of an installation. It signs, wraps and destroys by rule and keeps a journal of every use. Design: [HLD](../../docs/components/K18-keys-package-operations/hld.md), [LLD](../../docs/components/K18-keys-package-operations/lld.md) sections 1 to 4. Its certificate carries the name `k18`.

The unit is a hull: identity, contract and errors are real, and every operation answers `k18.unavailable.not_built` until it is built. What decides about a use is there already in `src/domain`: the key rules, the life of a key version, rings, the rate limit and the hash chain of the journal.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.key-service.v1` | 0.6 | provided |
| `k18.errors.v1` | 0.1 | the errors of the unit |
| `k18.key-rules.v1` | 0.1 | which component may do what with which key; compiled in |
| `k02.identity.v1` | – | called through [rust-trust](../../libs/rust-trust/README.md) for the list of revocations |

## Run locally

The unit runs in a container with the other units of an installation. It needs only K22 to start (I-23). `tools/containers/build.sh services/k18-keys` builds the image.

## Test

`cargo test` in this directory; no containers.

## Configuration

Only the settings of every unit ([rust-service](../../libs/rust-service/README.md)) and of the trust kernel ([rust-trust](../../libs/rust-trust/README.md): `K02_ADDRESS`), with the prefix `MYCELVION_K18_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K18_ISSUER` | – | Address of K02 as it stands in access tokens |

## Operations

Health as in every unit. One log line for each request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract. Only the verification keys can be read without one.
