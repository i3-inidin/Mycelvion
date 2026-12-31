# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Connections to PostgreSQL with the TLS of the installation, taken over from K18.
- The database of a unit: waiting at the start, one connection for all requests, and a health condition that names the server.
- Schema in numbered steps that run once, with the same table as the units in Go.
- `Fault`, which tells an outage that can pass from a defect.
- `local_database`, a PostgreSQL server in a container for tests, also on a way that ends without a word (`LocalDatabase::vanishing`).

### Fixed

- A connection to a server that has vanished without a word ends after 3 to 4 seconds, also when nobody asks anything over it, and a new one gives up after 2 seconds.
- A unit no longer waits for ever at its start when the server hangs while the schema is brought up to date.
- `local_database`, a PostgreSQL server in a container for tests. A test can back its database up and put it back.
