# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Enrolment at K22, renewal, and a certificate that survives a restart. `Identity::time_left` tells how long it is still valid.
- Trust bundle and revocation lists, with the limits of K22 LLD 5.
- Post-quantum TLS for servers, clients and an HTTP client.
- An authority inside the process for tests, behind the feature `local-ca`. It also gives certificates to programs that are not ours, such as a database.
