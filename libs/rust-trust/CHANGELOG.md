# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Evidence is written to K13 and counts only when K13 has confirmed it.
- Follower of K14's halt state, which decides from memory whether a call may start, and which lists what is halted in a scope.
- Follower of K02's list of revocations.
- Connections of a unit with the trust kernel, made from its settings.
- `local_kernel`, stand-ins of K02, K13 and K14 for tests.
