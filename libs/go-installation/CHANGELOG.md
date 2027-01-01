# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The units of an installation from their descriptions, with who calls, follows and uses whom, checked against the contracts. The code was a package of `tools/stand` before.
- `databases.Prepare`: one database and one login for each unit that has a database, with a password that the server never gets. `databases.Unneeded` names the logins and databases that no unit needs.
- `Audiences`, the components that each unit needs access tokens for, as K02 wants them in its configuration, and `Reachable`, those that the contracts allow a workload.
- `Configure` for the documents that only a test installation has.
- Who sends to a unit according to its configuration, such as the adapter of K11 to a guardian of K20 (`senders` in `k18.unit.v1` 0.14).
