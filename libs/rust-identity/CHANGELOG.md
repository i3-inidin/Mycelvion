# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Enrolment at K22, renewal, and a certificate that survives a restart.
- Trust bundle and revocation lists, with the limits of K22 LLD 5.
- Post-quantum TLS for servers, clients and an HTTP client.
- An authority inside the process for tests, behind the feature `local-ca`.
- A connection whose other end is gone without a word is given up after 10 seconds, and all addresses of a host share the time for a new one, so that calls get to another instance.
