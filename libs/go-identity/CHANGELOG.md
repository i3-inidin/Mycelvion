# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Component names, enrolment with K22, renewal, trust bundle and revocation lists.
- TLS settings for servers and clients with post-quantum algorithms only.
- `localca`, a certificate authority for tests and for the development stand-in of K22.
- Certificate and key can be kept over a restart of the process.
- A connection whose other end is gone without a word is given up after 10 seconds, so that calls get to another instance.
- A new connection goes to the first address of a host at which the component proves its name, and all addresses share the time. Before, one that did not answer hid the others for minutes. The calls to K22 have the same limits as all others.
- The trust anchors in PEM form, for programs that are not ours.
- A revocation list is loaded once for all connections that need it at the same time. Before, an older answer that arrived later than a newer one made a connection fail.
- Bundle and lists are loaded without checking K22 against the list that is being loaded; otherwise a component whose list was too old could never get a new one.

### Fixed

- A new peer is no longer refused when two revocation lists are loaded at the same time and the older one arrives last.
