# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Server that serves contracts with all checks of the interface catalogue, and streams of events that match the contract.
- Refusals are written into the evidence chain before the answer leaves, where the error catalogue asks for it.
- Errors of an operation in a form of its own, where its contract declares one, such as OAuth.
- Operations that also run during a halt.
- Client that calls by contract, keeps the origin of errors, repeats at most once, and follows streams of events.
- Start, settings, health and orderly end of a unit.
- Test installation with real identities, a stand-in for the collector of K15, and a log that tests can wait for.
- Addresses of the form `host:port`, and notices in the health report for faults that do not stop a unit.
- Certificates of the test installation as files, for programs that are not ours.
- Calls of an operation with a sample message, for tests that know only the contract.
- Small units inside tests, for libraries that work within a unit; programs that are not ours in containers.
- `companion`: identity, callers and limits for a program that is not ours and knows no certificates with ML-DSA.
- `telemetry`: every unit reports its state, its requests, its calls and its log to K15, with names from the contract `k15.telemetry.v1`.
- `companion` tells the program who calls, by the certificate of the caller.
- `telemetry`: a run is no attribute of a measurement any more, only of steps and log lines (`k15.telemetry.v1` 0.4). The store would keep a series for each run.
- `companion` passes the calls of a program on, only to the workloads named for it, and reaches a program that answers some paths at another address. `server.ListenPlain` takes these calls.
- `telemetry`: requests carry what K15 does with their error code, and every unit reports the largest error of its clock (`k15.telemetry.v1` 0.6). Times have three more limits, 3, 6 and 15 seconds. A measurement that is not what the contract says about its name is left out and counted as lost.
- `telemetry`: every request of an agent that ends with an error counts in `refusals`, by agent and code (`k15.telemetry.v1` 0.7). `Refused` counts a refusal inside an answer.

### Changed

- The longest time between two reports to K15 is one minute, no longer five: its alerts look at the last minutes.
- `telemetry` sends a message again only after the answers for which the protocol says so. Any other error means that a store of K15 has refused it: the message is lost and counted.
- What net/http says about a connection is a log line with a fixed text and the cause as its error.
- A stream that fails ends with the event `error` of its contract, evidenced and logged like a refused call, and the client passes it on as an error of the provider.
- A halt ends running streams, and with `WhileOpen` any other long work.

### Fixed

- A connection that is set up while a unit ends no longer holds it for 20 seconds.
- `server.ListenPlain` answers the beginning of an HTTP/2 connection itself. A companion recorded it as a refused call.
