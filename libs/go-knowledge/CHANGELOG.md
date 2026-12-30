# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Model of sources and knowledge spaces with the rules for data classes, age of rights, readers, trust and state.
- Package `records`: the schema of the metadata, with sources, knowledge spaces and the reports of connectors.
- Package `journal`: events of the knowledge layer that belong to a change.
- Package `originals`: originals in an S3-compatible store, sealed with a data key per revision.
- Package `program`: requests to programs that are not ours, and a watch over them.
