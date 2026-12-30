# k20-guardian

## Purpose

A guardian: the last barrier before one tool. It checks every request on its own once more and can only block. Design: [HLD](../../docs/components/K20-guardians/hld.md), [LLD](../../docs/components/K20-guardians/lld.md). Its certificate carries the name `k20`, or `k20-<name>` where an installation has several guardians.

Identity, contract, errors, halts, evidence and the document that configures the guardian are real. `src/domain` reads requests to a tool with a REST interface, rebuilds them, and checks them against action token and receipt; `guard.rs` has the order of all checks. Every operation answers `k20.unavailable.not_built` until it is built, and nothing is forwarded to the tool.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k20.guardian.v1` | 0.5 | provided |
| `k20.errors.v1` | 0.1 | the errors of the unit |
| `k20.configuration.v1` | 0.1 | the document of the operator |
| `k11.action-types.v1` | 0.5 | the parameters of the action types of the product; compiled in |
| `k11.receipt.v1` | 0.3 | checked on every request |
| `k11.parameter-corpus.v1` | 0.1 | tests: the same hashes as in K11 |
| `k19.action-token-claims.v1` | 0.4 | checked on every request |
| `k13.evidence.v1`, `k14.halt.v1` | – | called through [rust-trust](../../libs/rust-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K13 and K14. `tools/containers/build.sh services/k20-guardian` builds the image.

## Test

`cargo test` in this directory; no containers. One test runs the unit against stand-ins of the trust kernel.

## Configuration

The settings of every unit ([rust-service](../../libs/rust-service/README.md)) and of the trust kernel ([rust-trust](../../libs/rust-trust/README.md): `K13_ADDRESS`, `K14_ADDRESS`), with the prefix `MYCELVION_K20_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K20_CONFIGURATION_FILE` | – | File with the document `k20.configuration.v1`: tool, senders, targets and routes ([LLD](../../docs/components/K20-guardians/lld.md) 5.1). [An example](tests/configuration.json) is that of the test installation |

The unit reads the document once, when it starts. A document that does not match its contract, or that contradicts itself, ends the start.

## Operations

Health as in every unit; without a current halt state the unit is not ready. One log line for each request, without content.

## Security notes

- The unit holds no credential of the tool: K11 sends it with each request (ADR-0033). The document that configures it never contains one.
- What a guardian detects can be read without a certificate, so that nobody expects more of it than it does.
