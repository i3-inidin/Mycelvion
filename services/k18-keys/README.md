# k18-keys

## Purpose

The key service: the only way to the keys of an installation. It signs, wraps and destroys by rule and keeps a journal of every use. Design: [HLD](../../docs/components/K18-keys-package-operations/hld.md), [LLD](../../docs/components/K18-keys-package-operations/lld.md) sections 1 to 4. Its certificate carries the name `k18`.

The unit is a hull: identity, contract, errors and database are real, and every operation answers `k18.unavailable.not_built` until it is built. What decides about a use is there already in `src/domain`: the key rules, the life of a key version, rings, the rate limit and the hash chain of the journal. `src/adapters/database` keeps the key versions and the journal. The keys themselves are in a key store behind the port `src/domain/store.rs`; `src/adapters/test_store.rs` is the one for development and tests.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.key-service.v1` | 0.6 | provided |
| `k18.errors.v1` | 0.1 | the errors of the unit |
| `k18.key-rules.v1` | 0.1 | which component may do what with which key; compiled in |
| `k02.identity.v1` | – | called through [rust-trust](../../libs/rust-trust/README.md) for the list of revocations |

## Run locally

The unit runs in a container with the other units of an installation. It needs only K22 and its own database to start (I-23). `tools/containers/build.sh services/k18-keys` builds the image.

## Test

`cargo test` in this directory. `tests/integration` starts PostgreSQL in a container, so Docker must be there.

## Configuration

Only the settings of every unit ([rust-service](../../libs/rust-service/README.md)) and of the trust kernel ([rust-trust](../../libs/rust-trust/README.md): `K02_ADDRESS`), with the prefix `MYCELVION_K18_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K18_ISSUER` | – | Address of K02 as it stands in access tokens |
| `MYCELVION_K18_DATABASE_ADDRESS` | – | PostgreSQL as `host:port`; it must speak TLS 1.3 with `X25519MLKEM768` and show a certificate of the installation |
| `MYCELVION_K18_DATABASE_SERVER` | `k18-database` | Name in that certificate |
| `MYCELVION_K18_DATABASE_NAME` | – | Name of the database, which belongs to the unit alone |
| `MYCELVION_K18_DATABASE_USER` | – | User that owns the database |
| `MYCELVION_K18_DATABASE_PASSWORD_FILE` | – | File with the password of the user |

## Operations

- **Health** as in every unit. Without its database the unit is not ready, and it goes on by itself when the database is back.
- **Log:** one line for each request, without content.
- **Schema:** the unit brings its database to its own version when it starts, one step after the other (`src/adapters/database/migrations`). A step that has run never changes. An older program refuses the database of a newer one.
- **Journal:** the table `journal` has one chain for each instance that runs at the same time (`k18-1`, `k18-2` and so on). An instance that starts goes on with the first chain that nobody holds.

## Security notes

- A call needs the certificate of a consumer of the contract. Only the verification keys can be read without one.
- The unit shows its database both its certificate and a password, and accepts only the server with the right name. The database holds no key material.
- A trigger keeps the program from changing the journal. Whoever has the rights of the unit can remove it; what they change then no longer fits the chain.
