# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Enrolment at K22, renewal, and a certificate that survives a restart. `Identity::time_left` tells how long it is still valid.
- Trust bundle and revocation lists, with the limits of K22 LLD 5.
- Post-quantum TLS for servers, clients and an HTTP client.
- An authority inside the process for tests, behind the feature `local-ca`. It also gives certificates to programs that are not ours, such as a database.
- An authority inside the process for tests, behind the feature `local-ca`.
- A connection whose other end is gone without a word is given up after 10 seconds, so that calls get to another instance.
- A new connection goes to the first address of a host at which the component proves its name, and all addresses share the time. When the caller gives up sooner, the next attempt begins with another address. Before, one that did not answer hid the others.
