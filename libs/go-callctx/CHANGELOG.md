# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Purpose, run, trace and deadline of a call, in headers and in the Go context. Each request and each call is a step of the trace.
- Verification of access tokens with proof of possession, replay protection and cut-offs for everything a token names.
- Proofs of possession for requests for a token, and the key such a proof was made with.
- Verification of a token that comes as a text, for exchanges, and an error of its own for what was revoked.
- The area of a call that a component makes on its own account.

### Changed

- `Verifier.Keys` is a `jose.Keys`: it runs the check of a signature with the keys, and once more with newer ones when the key is unknown.
- How many proofs of possession are remembered follows from the highest target of a unit, 2,000 calls a second: 242,000, or `Proofs.Limit`, each for 90 seconds after it was made ([K02 LLD](../../docs/components/K02-identity/lld.md) 4.3). It was 100,000 for 120 seconds, enough for 833 calls a second. A proof takes at most 100 bytes, whatever is in it, and old ones leave every second and no longer only when the memory is full.

### Fixed

- A full memory of proofs says so, with `ErrOverloaded`. Before, every call was refused as "proof was used before", as if something were wrong with its token.
