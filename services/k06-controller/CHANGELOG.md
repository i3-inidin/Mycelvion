# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Front agents start no session while the operator feature `front.agents` is off in their area (`k06.forbidden.feature_off`).

### Changed

- `k06.runtime.v1` 0.7: K01 and K07 start sessions also on their own account; every operation says who may call it and what it can answer; triggers of a schedule or an event take everything from the signed standing order; new operations for the fires of a trigger.
