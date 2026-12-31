# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Problems with origin and hops, created only from a component's error catalogue, which also says whose reason belongs into the evidence chain.
- Reading and writing problems as HTTP answers.
- `Shared`: a catalogue with only the reasons every component has.
- `Event` and `Decode`: a problem as the last event of a stream.
- `Problem.Run`: the run of an error, for forms of errors that a person sees.
- `Problem.Provider`: the component whose failure an error tells, and `Lacking`, which finds these components in an error.
