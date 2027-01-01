# go-callctx

## Purpose

The mandatory context of every call between components (I-01, [interface catalogue](../../docs/02-interface-catalog.md) 3): purpose, run, trace and deadline, and the offline verification of K02 access tokens with their proof of possession ([K02 LLD](../../docs/components/K02-identity/lld.md) 4). Consumers: `go-service`, every Go service, K02 (tests).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k02.access-token.v1` | 0.3 | verified |
| Interface catalogue, section 3 | 1.8 | implemented |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. Every check of a token and of a proof has a case that fails it.

## Configuration

None; the service passes issuer, audience, keys and cut-off list to `Verifier`.

## Operations

None.

## Security notes

- Tokens are ML-DSA-65 only, for exactly one component, at most 5 minutes old, step tokens at most 3.
- A proof is bound to method, address and token, is at most 60 seconds old and is accepted once per instance. An instance remembers 242,000 of them, each for 90 seconds after it was made: enough for 2,000 calls a second, in at most 24 MB. When there is no place, the call is refused with `ErrOverloaded` and never let through. Crossings also consume step tokens in their database.
- A cut-off counts for everything the token names: person, agent, runtime, delegation, area and task plan. For people the time of the sign-in counts, for the rest the time of issue.
- Without keys or without a current cut-off list the answer is "cannot be verified", and the component halts; it never accepts the token.
- After an emergency rotation K02 signs at once with a key that the verifier does not have yet. `Verifier.Keys` therefore asks once more before a token by an unknown key is refused; without an answer it is "cannot be verified" as well.
- The caller's name comes from its certificate, never from a header.
