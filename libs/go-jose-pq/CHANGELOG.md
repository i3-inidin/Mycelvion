# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Compact JWS with ML-DSA-65, verified against a stated type, algorithm list and key lookup.
- Dual signature sets, attached, detached and in header form.
- Public keys as JWK with thumbprints, key sets that can be read, listed and published, and the external μ of FIPS 204.
- Public keys as JWK with thumbprints, key sets that can be read, published and listed, and the external μ of FIPS 204.
- `ErrUnknownKey`: the key of a signature can be newer than the key set. The type `Keys` runs a check with the keys and once more with newer ones, and `Keys.VerifyCompact` does so for a token; `ErrNoKeys` says that there are none, which is a halt.
- `Past`, `LockedKey`, `Claim` and `Confirmation`: what the key service says about signatures by keys that it has locked. `ErrUnconfirmed` says that it has no record of them, which is no proof of a forgery.
- `ErrKeyReplaced`: a signer says that another key signs now, and `SignCompact` and `SignSet` sign once more with that one.
