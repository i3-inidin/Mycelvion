# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Server that serves contracts with all checks of the interface catalogue.
- Refusals are recorded before the answer leaves, where the error catalogue asks for it.
- Operations that also run during a halt.
- Client that calls by contract, keeps the origin of errors, repeats at most once, and follows streams of events.
- A provider can have its own code for the case that it refuses the caller.
- Start, settings, health, log and orderly end of a unit.
- A second listener for requests that belong to no contract, and the same accounts for them.
- Reports to K15: measurements (counters, levels and times), steps of runs and log lines, with the names of `k15.telemetry.v1`. Requests carry what K15 does with their code, refusals of agents are counted, and a measurement that differs from the contract is lost.
- `local_installation`, with which tests let components call each other over real connections. Several installations can share an authority.
- `local_container`, with which tests run a program that is not ours, such as a database.
