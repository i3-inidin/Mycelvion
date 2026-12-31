# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Certificate, users, limits and health for a program that is not ours.
- Other components learn from the companion whether the program works (`k18.unit-health.v1`).
- The calls of the program itself, only to the workloads named for it, and programs that answer some paths at another port.
- Programs that are called with gRPC.
- A database for the program, which gets neither the certificate nor the password.
