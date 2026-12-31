# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Checkpoints as signed notes with two signatures: written with the keys of K18, checked with the keys the reader trusts.
- Proofs that a tree contains an entry or the tree of an earlier checkpoint.
- A signer for tests, and `checkpointtest.Grow`: a tree over given leaves with its proofs.
- Time stamps by RFC 3161: the question, the check of the answer and of a kept time stamp, and an authority for tests.
- `timestamptest.Template` and `timestamptest.With`: an authority for a program in which no test runs, with a certificate from somebody else.
- `timestamp.ParseCertificates`: certificates from a configuration. One that is damaged is an error and no longer left out.
- `OpenBy`: which two of the given keys have signed a note, for whoever keeps the keys beside it or hands it to somebody without the keys of the installation.

### Fixed

- `OpenWith` reads the keys of K18 once more when a note has a signature by a key that nobody knows. `OpenBy` says so with `jose.ErrUnknownKey`.
