# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The order in which K10 tries the models for a call, and a circuit breaker for every provider; the calls that use both follow.
- `listUsableModels`: the models that a person or agent may use for a data class, by the catalogue, the rules of the area, the admissions of K04 and the decision of K03.
- The catalogue: providers, models, quality results and routing rules, with the right `model.manage`, evidence, events, and revisions against lost updates.
- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
