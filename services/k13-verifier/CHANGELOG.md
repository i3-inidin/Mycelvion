# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The check of an audit package (`k13.audit-package.v1`): signatures of the checkpoints, consistency between them, inclusion, content and order of the entries, their fields and writers, time stamps, and how an epoch begins after a restore. Lost entries that no checkpoint is about are named as what only the installation knows.
- What the reader knows from somewhere else: keys of the installation, certificates of time-stamping authorities, and checkpoints from an earlier time.
- A report for people, and a result for programs.
