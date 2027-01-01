# rust-callctx

## Purpose

The mandatory context of every call between components (I-01, [interface catalogue](../../docs/02-interface-catalog.md) 3): purpose, run, trace and deadline, and the offline check of K02 access tokens with their proof of possession ([K02 LLD](../../docs/components/K02-identity/lld.md) 4). It is the counterpart of [`go-callctx`](../go-callctx/README.md) and behaves the same. Consumers: `rust-service`, `rust-trust`, K18.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k02.access-token.v1` | 0.3 | verified |
| Interface catalogue, section 3 | 1.8 | implemented |

## Run locally

Not a program. The feature `local-issuer` gives tests an issuer of tokens inside the process; name it only under `dev-dependencies`.

## Test

`cargo test --all-features` in this directory. Every check of a token and of a proof has a case that fails it.

## Configuration

None; the service passes issuer, audience, keys and cut-off list to `Verifier`.

## Operations

None.

## Security notes

- Tokens are ML-DSA-65 only, for exactly one component, at most 5 minutes old, step tokens at most 3.
- A proof is bound to method, address and token, is at most 60 seconds old and is accepted once per instance. An instance remembers 242,000 of them, each for 90 seconds after it was made: enough for 2,000 calls a second, in at most 24 MB. When there is no place, the call is refused with `TokenFault::Overloaded` and never let through.
- A cut-off counts for everything the token names: person, instructing person, agent, runtime, delegation, area and task plan. For people the time of the sign-in counts, for the rest the time of issue.
- Without keys or without a current cut-off list the answer is "cannot be verified", and the component halts; it never accepts the token.
- The caller's name comes from its certificate, never from a header.
- Not built yet, because no Rust component needs it: getting tokens from K02 and proving their possession.
