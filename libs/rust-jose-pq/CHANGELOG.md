# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Verification of compact JWS against a stated type, algorithm list and key lookup.
- Public keys as JWK with thumbprints, and key sets.
- Dual signature sets, attached and detached.
- `Refusal::UnknownKey` names the key that the verifier does not accept, and `KeySet::may_lack` says whether a newer set could have it.
