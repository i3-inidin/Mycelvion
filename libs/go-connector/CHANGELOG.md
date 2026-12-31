# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Package `connector`: what the adapter of a standard has to answer.
- Package `syncs`: keeps K09 in step with a source, in full, by its changes, or only its rights.
- Package `keeper`: calls `k09.ingest.v1`.
- Package `worker`: the unit around an adapter, with `startSync` and `health` of `k09.connector.v1`.
- Package `connectortest`: a stand-in for K09, a source in memory, and the tests that every connector passes.
