# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Operations of OpenAPI contracts: matching, callers, addresses, and the checks of parameters, bodies, answers and events of streams.
- Contracts that describe one JSON document.
- Types of the evidence chain with their writers and fields.
- Events of AsyncAPI contracts with their subjects and forms.
- Percent-encoding of values in paths, also for those who read other paths than those of a contract.
- Error catalogues, and problems with their origin, the way back, and what K15 does with them.
- `Problem::provider`: the component whose failure an error tells, and `lacking`, which finds this component in an error.
