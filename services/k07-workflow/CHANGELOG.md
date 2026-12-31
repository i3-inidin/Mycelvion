# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- The engine as a program of its own, `k07-temporal`, and the connection with it: a run goes on at its time or when there is news, and stands still while K07 cannot work. No run uses it yet.
- Definitions are read from YAML and from K04, and their order, names and times are checked. Expressions are not checked yet, and no operation reads a definition.
- The contracts of stage 2: `k07.workflow.v1` 0.4, `k07.definition.v1` 0.2, `k07.events.v1` 0.2.
