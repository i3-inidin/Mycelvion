# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The check of an audit package (`k13.audit-package.v1`): signatures of the checkpoints, consistency between them, inclusion, content and order of the entries, their fields and writers, time stamps, and how an epoch begins after a restore. Lost entries that no checkpoint is about are named as what only the installation knows.
- What the reader knows from somewhere else: keys of the installation, certificates of time-stamping authorities, and checkpoints from an earlier time.
- A report for people, and a result for programs.
- Exact types: an entry by another unit of the component is a fault.
- The verifier knows every version of a type that a release has written, and the next one. An entry is checked against the version that it names (K13 LLD 5.3). A restore or a gap of time stamps in a version that it does not know is named as not checked and is no fault.

### Changed

- The name of a component among the writers of a type no longer means the units that people outside the organisation reach (`k01-front`, `k01-voice`, voice adapters). A type names them itself.
