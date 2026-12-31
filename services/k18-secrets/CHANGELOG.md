# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Credentials of components for systems outside: people store, replace and destroy them, and only the holder reads them.
- Upkeep: what the evidence chain calls destroyed is destroyed here too, overlaps end, and the health report names credentials that expire.
- The unit with identity, contracts, halts, evidence and events.

### Fixed

- After the evidence chain has lost entries and begun a new epoch, a destruction in it counts for versions of the epoch before, and new values can be stored. **No installation has run the versions before in a new epoch, so nothing looks for destructions that they would have skipped there more than an hour ago.**
- A destruction that the evidence chain has kept is completed also when the chain has lost other entries and begun a new epoch before the next comparison, and after a restore.
