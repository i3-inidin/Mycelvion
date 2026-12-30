# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Server that serves contracts with all checks of the interface catalogue, and streams of events that match the contract.
- Refusals are written into the evidence chain before the answer leaves, where the error catalogue asks for it.
- Errors of an operation in a form of its own, where its contract declares one, such as OAuth.
- Operations that also run during a halt.
- Operations that are called from outside the platform, by somebody whose proof the unit checks itself.
- Client that calls by contract, keeps the origin of errors, repeats at most once, and follows streams of events.
- Start, settings, health and orderly end of a unit.
- Test installation with real identities, a stand-in for the collector of K15, and a log that tests can wait for.
- Addresses of the form `host:port`, and notices in the health report for faults that do not stop a unit.
- Certificates of the test installation as files, for programs that are not ours.
- Calls of an operation with a sample message, for tests that know only the contract. A call has the purpose that the contract fixes.
- Small units inside tests, for libraries that work within a unit; programs that are not ours in containers.
- `companion`: identity, callers and limits for a program that is not ours and knows no certificates with ML-DSA.
- `telemetry`: every unit reports its state, its requests, its calls and its log to K15, with names from the contract `k15.telemetry.v1`.
- `companion` tells the program who calls, by the certificate of the caller.
- `servicetest.Outside`: a host of the outside world and its browsers, for tests of units with an outer door.
- `door`: the outer door of a unit that people reach, with a certificate of its own and a log without the addresses of their devices.
- A unit can tell a caller from outside with a code of its own what they have to do, such as signing in.
- An answer names the run in the header `Mycelvion-Run` when the caller has not named one. Errors in a form of their own know the run too.
- A handler can go on with an earlier run, such as that of a sign-in; its answers and errors name it.

### Changed

- What net/http says about a connection is a log line with a fixed text and the cause as its error.
- A stream that fails ends with the event `error` of its contract, evidenced and logged like a refused call, and the client passes it on as an error of the provider.
- A halt ends running streams, and with `WhileOpen` any other long work.

### Fixed

- A connection that is set up while a unit ends no longer holds it for 20 seconds.
- The error of a provider that does not answer no longer has the query of the request.
