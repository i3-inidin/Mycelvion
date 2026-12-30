# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contract and errors; its operations are not built yet.
- What decides about a use of a key: key rules, key versions, rings, rate limit and the hash chain of the journal.
- The database of the unit: its schema, the table of key versions, and the journal, which every instance writes as a chain of its own.
- What the unit needs from a key store, and the key store for development, which keeps its keys in a file of the state directory.
