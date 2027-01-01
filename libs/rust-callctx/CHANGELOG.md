# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Purpose, run, trace and deadline of a call: reading, writing and passing on. Every request is a step of its own in its trace.
- The check of access tokens and their proofs of possession, with the cut-off list of K02.
- The agent behind a call, if one acts for the person.
- An issuer of tokens for tests, behind the feature `local-issuer`.

### Changed

- How many proofs of possession are remembered follows from the highest target of a unit, 2,000 calls a second: 242,000, or what `Verifier::remembering` says, each for 90 seconds after it was made ([K02 LLD](../../docs/components/K02-identity/lld.md) 4.3). It was 100,000 for 120 seconds, enough for 833 calls a second. A proof takes at most 100 bytes, whatever is in it, and old ones leave every second and no longer only when the memory is full.

### Fixed

- A full memory of proofs says so, with `TokenFault::Overloaded`. Before, every call was refused as "proof was used before", as if something were wrong with its token.
