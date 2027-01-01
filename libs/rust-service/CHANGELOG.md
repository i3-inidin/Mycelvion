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
- Every unit tells the readiness check and K15 whether it can do its work, since when, and for which components it waits (`k18.unit-health.v1`).
- A unit lets other components in as soon as it has its certificate, no longer after its whole start. Until its component is there, it answers with `unavailable.starting`.
- The errors of `Client` name the component that has failed (`Problem::provider`), and `Client::missing` is the error of a component that lacks something of a provider.
- A second listener for requests that belong to no contract, and the same accounts for them. `in_time` gives its calls the earlier end that those of a contract have.
- Reports to K15: measurements (counters, levels and times), steps of runs and log lines, with the names of `k15.telemetry.v1`. Requests carry what K15 does with their code, refusals of agents are counted (`Telemetry::refused` counts one that only the unit knows), and a measurement that differs from the contract is lost.
- `local_installation::run_while`, which runs a unit while a test looks at it. When the unit ends early, the test shows the reason of the unit.
- `local_installation::Reserved`, an address that nobody else gets before the unit under test listens there.
- `local_installation`, with which tests let components call each other over real connections. Several installations can share an authority.
- `local_container`, with which tests run a program that is not ours, such as a database, also on a way that ends without a word (`Container::join`).

### Changed

- A unit waits at its start for as long as another component is missing. It ended after two minutes before, and stayed away when nobody started it again. The setting `START_WAIT` is gone. While the reason stays the same, the log has it once a minute.
- Times are sorted into three ranges more, with the limits 15, 20 and 30 ms, so that K15 can tell whether decisions keep their targets. A timer has 22 series instead of 19 for every combination of values.

### Fixed

- A call whose proof of possession finds no place in the memory ends with `unavailable.overloaded`, and no longer with `forbidden.identity`.
- A whole number in a body that is written like `2.0` ends with `invalid.request` and its place, and no longer as a defect of the component (`internal.unexpected`). `Request::read` returns `Unread`, whose `problem` is the one for the caller.
- A caller that waits no longer than the time limit of a provider gets the answer of that provider also when it is too slow. Both stopped at the same moment before, and the caller saw only silence. The work of a call now ends a tenth of its time earlier, and 200 ms at most.
- `unavailable.deadline` of a provider is the error of the caller's own run only when that run has no time left. Otherwise it is the failure of the provider, as its silence was, such as `halted.evidence`.
- The check of an access token ends with the deadline of its call.
