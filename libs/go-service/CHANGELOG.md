# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Server that serves contracts with all checks of the interface catalogue, and streams of events that match the contract.
- Refusals are written into the evidence chain before the answer leaves, where the error catalogue asks for it.
- Operations that also run during a halt.
- Client that calls by contract, keeps the origin of errors, repeats at most once, and follows streams of events.
- Start, settings, health and orderly end of a unit.
- Test installation with real identities, and a log that tests can wait for.
