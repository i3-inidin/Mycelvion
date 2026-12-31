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
