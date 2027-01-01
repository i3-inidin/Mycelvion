# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Publishing and following of events that are checked against the contract on both sides.
- Rights, streams, consumers and server configuration of the transport from the contracts.
- `transport.CheckRights` says whether the server works with the configuration for the given units. Without an answer within five seconds its item is `unknown`.
- `transport.Compare` names every user and every setting in which two configurations of the server differ, and for a user the rights that are missing or too much.
- The rule that a follower must survive an old event that comes again, and how it is tested.
- NATS server in a container for tests.
- Measurements: events published and handled by subject and outcome, and the time until an event is handled.

### Changed

- `transport.Prepare` says for each stream and consumer whether it was made, right or different, and no longer adapts what is there. It also names the streams and consumers that no unit needs.

### Security

- A unit that only watches events may publish nothing. Its empty list of subjects was no limit for the server, so it could publish the events of every component and administer the streams.
- `github.com/klauspost/compress` 1.21.0: 1.20.0 stops at a crafted frame (CVE-2026-116591). NATS uses it only over WebSocket, which no unit does.
- `golang.org/x/crypto` 0.62.0, without the unsafe package `openpgp` (GO-2026-5932), which nothing here used.
