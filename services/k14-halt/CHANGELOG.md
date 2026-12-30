# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Rules of the kill switch: halts of all scopes, the second person for the installation, release with observation and the return from it, entries for the evidence chain and events.
- Several nodes with the same halts: Raft over mTLS, one port for the nodes only, forming of a cluster by permission, no vote without data, and no answer without a majority.
- The unit runs: settings, health, and the state of the halts, once and as a stream (`getState`, `streamState`).
- People and K21 order halts; the second person confirms one of the installation; people release halts, signed by K18, and see those that they may order or release. While K03 is away, a remembered role is enough to halt.
