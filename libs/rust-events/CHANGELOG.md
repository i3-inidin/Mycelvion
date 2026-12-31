# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- `Outbox`: events that belong to a change of the database go to the event transport, in their order and at least once.
- `local_transport`, a NATS server in a container for tests.

### Security

- `local_transport`: a component without events may publish nothing; the server took its empty list for no limit.
