# go-jose-pq

## Purpose

Post-quantum JWS for Go: compact JWS with ML-DSA-65 for tokens, plans and DPoP proofs, and the dual `SignatureSet` of [`common.yaml`](../../contracts/common.yaml) for everything verified longer than a year ([guideline 7.3](../../docs/guidelines/07-post-quantum-cryptography.md), [K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 4.2 and 4.11). Consumers: `go-callctx`, `go-k18client`, K02, K11, K13, K14, K19 and every verifier.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` (`Signature`, `SignatureSet`, `SignatureSetHeader`) | 0.4 | implemented |
| `k18.verification-keys.v1` (JWK set) | 0.4 | read |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. `testdata/` holds the example of RFC 9964, appendix A.1; all other keys are made during the test.

## Configuration

None.

## Operations

None.

## Security notes

- No cryptography of its own: signatures come from `crypto/mldsa`, `crypto/ed25519` and `crypto/ecdsa`.
- A verifier states type, algorithms and keys. The header of a message only selects among the accepted keys.
- **A key that is missing in the set** is `ErrUnknownKey` when a newer set could have it, and otherwise only `ErrKey`. A version that is older than another one in the set was locked or destroyed, so it is refused without another look. Do not ask for the keys yourself: take a `Keys`, which `go-trust` provides, and give it the whole check.
- **`ErrNoKeys` is never a refusal.** Nobody could say whether the signature is right, so the component halts.
- `SignatureSet.Verify` needs one classical **and** one post-quantum signature; one alone is refused.
- `LocalSigner` is for keys a component makes for itself, such as its DPoP key. Every other key stays in K18, reached through the `Signer` and `DualSigner` interfaces.
- `ExternalMu` lets K18 sign without seeing the message.
