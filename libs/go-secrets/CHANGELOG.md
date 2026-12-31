# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Credentials of a unit: read from K18 when a call needs them, kept in memory for as long as K18 allows, given up when K18 tells a change or the system outside refuses them.
- Stand-in for the credentials of K18 in tests.
