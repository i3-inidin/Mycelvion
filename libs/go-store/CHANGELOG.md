# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Post-quantum TLS connection to PostgreSQL, numbered schema steps, and transactions whose failures carry the unit's reason.
- Outbox for evidence entries and events that belong to a change.
- Steps of an outbox for one kind of messages, which write the next message together with the removal of the first.
- Repeated requests: `once` answers a repeat with the answer of the first request.
- `Dispensable` for a unit that stays ready while its database does not answer.
- `Last` for work that is done when a unit ends, before its connections close.
- Repeated requests: `once` answers a repeat with the answer of the first request, and forgets a person whose data is
  erased.
- PostgreSQL server in a container for tests, also one that vanishes (`storetest.Vanishing`), and its administrator for whoever prepares databases (`storetest.Administrator`).
- Tables of libraries in the database of a unit (`store.Part`).
- `Lend`: the database of a program that is not ours, which gets neither the certificate nor the password.
- Measurements: connections in use and their limit, and the age of the oldest message that waits in an outbox.

### Changed

- The error of a database that does not answer names its server, so that the health of the unit says for whom it waits.

### Fixed

- A server that vanishes without a word or hangs no longer keeps callers waiting until they give up: silent connections end, those that rest are closed together, and a dead one gives its place back at once.
- The connections that a program gets from `Lend` end as well when the server has vanished.
- `storetest.Outage` lets the server go on also when the function ends the test, so that the tests after it do not fail for that reason.
