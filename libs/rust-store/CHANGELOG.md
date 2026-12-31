# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Connections to PostgreSQL with the TLS of the installation, taken over from K18.
- The database of a unit: waiting at the start, one connection for all requests, and a health condition that names the server.
- Schema in numbered steps that run once, with the same table as the units in Go.
- `Fault`, which tells an outage that can pass from a defect.
- `local_database`, a PostgreSQL server in a container for tests. A test can back its database up and put it back.
