# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Server that serves contracts with all checks of the interface catalogue, and streams of events that match the contract.
- Refusals are written into the evidence chain before the answer leaves, where the error catalogue asks for it.
- Errors of an operation in a form of its own, where its contract declares one, such as OAuth.
- Operations that also run during a halt.
- `Provided.FormFor`: a form of errors that depends on the request, also when it is refused before its handler.
- Operations that are called from outside the platform, by somebody whose proof the unit checks itself.
- Client that calls by contract, keeps the origin of errors, repeats at most once, and follows streams of events.
- Start, settings, health and orderly end of a unit.
- Test installation with real identities, a stand-in for the collector of K15, and a log that tests can wait for.
- Addresses of the form `host:port`, and notices in the health report for faults that do not stop a unit.
- Certificates of the test installation as files, for programs that are not ours.
- Calls of an operation with a sample message, for tests that know only the contract. A call has the purpose that the contract fixes.
- Small units inside tests, for libraries that work within a unit; programs that are not ours in containers.
- `companion`: identity, callers and limits for a program that is not ours and knows no certificates with ML-DSA.
- `eventstream`: the reader of Server-Sent Events, which only the client had so far, also for streams from outside.
- `Events.StayAlive`: signs of life in a stream without news.
- `Request.TakeStream`: a place for the stream before the handler does what cannot be undone.
- `telemetry`: every unit reports its state, its requests, its calls and its log to K15, with names from the contract `k15.telemetry.v1`.
- `companion` tells the program who calls, by the certificate of the caller.
- `telemetry`: a run is no attribute of a measurement any more, only of steps and log lines (`k15.telemetry.v1` 0.4). The store would keep a series for each run.
- `companion` passes the calls of a program on, only to the workloads named for it, and reaches a program that answers some paths at another address. `server.ListenPlain` takes these calls.
- `Gauge.Forget` leaves a level out of the reports while the unit does not know it.
- `answers`: answers of other components, kept for as long as those allow and asked for once.
- `Client.Timeout`: how long a call waits, for callers that must know whose time was over.
- `companion` passes calls of gRPC on over HTTP/2, with the outcome that follows the answer.
- `telemetry`: requests carry what K15 does with their error code, and every unit reports the largest error of its clock (`k15.telemetry.v1` 0.6). Times have three more limits, 3, 6 and 15 seconds. A measurement that is not what the contract says about its name is left out and counted as lost.
- `telemetry`: every request of an agent that ends with an error counts in `refusals`, by agent and code (`k15.telemetry.v1` 0.13). `Refused` counts a refusal inside an answer.
- `servicetest.Outside`: a host of the outside world and its browsers, for tests of units with an outer door.
- `door`: the outer door of a unit that people reach, with a certificate of its own and a log without the addresses of their devices.
- A unit can tell a caller from outside with a code of its own what they have to do, such as signing in.
- An answer names the run in the header `Mycelvion-Run` when the caller has not named one. Errors in a form of their own know the run too.
- A handler can go on with an earlier run, such as that of a sign-in; its answers and errors name it.
- `containertest`: a second way to a program that can break without a word (`Container.Join`).
- A part of a unit can wait until the unit is ready for the first time.
- Every unit tells the readiness check and K15 whether it can do its work, since when, and for which components it waits (`k18.unit-health.v1`).
- `door.Problem` and `door.Problems`: the form of errors for callers from outside, without their origin, for every unit with an outer door.
- `UnknownForm`: a request that no contract knows can get its refusal in a form of its own, such as a page for a browser, and has a run.
- `Provided.Strangers`: a form of errors for callers without a certificate, who may learn less than a component.
- An error in a form of its own that has the field `problem` keeps the way to its origin: `client.Declared.Problem`.
- `schedule`: work that no request asks for, once or again and again, and not during a halt. It was a part of K05 before.
- `client.Input.OwnToken`: a component shows a token of its own to an operation that takes calls with and without one.

### Changed

- A unit waits at its start for as long as another component is missing. It ended after two minutes before, and stayed away when nobody started it again. The setting `START_WAIT` is gone. While the reason stays the same, the log has it once a minute.
- A unit lets other components in as soon as it has its certificate, no longer after its whole start. Until its component is there, it answers with `unavailable.starting`.
- A unit without an error catalogue of its own has the reasons of every component.
- The errors of `client` name the component that has failed (`Problem.Provider`).
- The longest time between two reports to K15 is one minute, no longer five: its alerts look at the last minutes.
- `telemetry` sends a message again only after the answers for which the protocol says so. Any other error means that a store of K15 has refused it: the message is lost and counted.
- What net/http says about a connection is a log line with a fixed text and the cause as its error.
- A stream that fails ends with the event `error` of its contract, evidenced and logged like a refused call, and the client passes it on as an error of the provider. When the operation has a form of its own for problems, the event has it too.
- A halt ends running streams, and with `WhileOpen` any other long work.
- Times are sorted into three ranges more, with the limits 15, 20 and 30 ms, so that K15 can tell whether decisions keep their targets. A timer has 22 series instead of 19 for every combination of values.

### Fixed

- A call whose proof of possession finds no place in the memory ends with `unavailable.overloaded`, and no longer with `forbidden.identity`.
- The error about a malformed value in a body names its place, and no longer repeats the value in the answer and the log.
- A whole number in a body that is written like `2.0` or is larger than its type ends with `invalid.request` and its place, and no longer as a defect of the component (`internal.unexpected`).
- A connection that is set up while a unit ends no longer holds it for 20 seconds.
- Over HTTP/1.1 an answer can take longer than the 30 seconds in which a request has to come in.
- A caller that leaves while the handler works is no error of the component: there is neither an entry of a refusal nor an alarm.
- An answer without a body no longer leaves the warning `answer not sent` in the log.
- `server.ListenPlain` answers the beginning of an HTTP/2 connection itself. A companion recorded it as a refused call.
- The error of a provider that does not answer no longer has the query of the request.
- A value in the body that the schema allows but that is malformed, such as a hash that is too short, is answered with `invalid.request` and no longer with `internal.unexpected`.
- A caller that waits no longer than the time limit of a provider gets the answer of that provider also when it is too slow. Both stopped at the same moment before, and the caller saw only silence. The work of a call now ends a tenth of its time earlier, and 200 ms at most.
- `unavailable.deadline` of a provider is the error of the caller's own run only when that run has no time left. Otherwise it is the failure of the provider, as its silence was, such as `halted.evidence`.
- The check of an access token ends with the deadline of its call.
