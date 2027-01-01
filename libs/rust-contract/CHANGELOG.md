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
- Exact types of the evidence chain: their writers are names of units, and no other unit of the component may write them.
- A type of evidence has versions: `Contract::evidence_version` finds the one that this release writes or the next one, and `Contract::newest_version` the highest. `Contract::evidence_type` stays the version that this release writes.

### Changed

- The name of a component in a list of consumers or writers no longer means the units that people outside the organisation reach (`k01-front`, `k01-voice`, voice adapters). A list names them itself.
