# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Purpose, run, trace and deadline of a call: reading, writing and passing on. Every request is a step of its own in its trace.
- The check of access tokens and their proofs of possession, with the cut-off list of K02.
- The agent behind a call, if one acts for the person.
- An issuer of tokens for tests, behind the feature `local-issuer`.
