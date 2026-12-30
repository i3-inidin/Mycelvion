# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The signer: compares the tree with the last checkpoint every 5 seconds, signs it every minute or after 10,000 entries, and halts when the tree contradicts what was signed.
- The register of all checkpoints and of the keys that signed them.
- `latestCheckpoint`, `getCheckpoint` and `health`, with an entry for every call that is refused.
- The events `k13.checkpoint.created` and `k13.halted`.
