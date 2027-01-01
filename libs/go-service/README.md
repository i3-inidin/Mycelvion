# go-service

## Purpose

The frame every Go component runs in, so that the rules of [ADR-0042](../../docs/decisions/ADR-0042.md) and the [interface catalogue](../../docs/02-interface-catalog.md) 3 to 5 exist once. Consumers: every Go service.

| Package | What it does |
|---|---|
| `unit` | Start, settings, enrolment, the entrance for other components, health, orderly end |
| `server` | Serves contracts: checks each request, runs the handler, checks the answer |
| `client` | Calls another component by contract: context, answer check, error chain, at most one repeat |
| `answers` | Keeps answers of another component for as long as it allows, and asks once for all calls that need the same |
| `eventstream` | Reads Server-Sent Events of our own components and of systems outside |
| `schedule` | Does the work that no request asks for, once or again and again, and not during a halt |
| `config` | Reads settings from the environment and reports all faults together |
| `companion` | Stands between a program that is not ours and the installation, in both directions, with the identity of the program |
| `door` | The outer door of a unit that people reach: a listener with a certificate that browsers know, a log without the addresses of their devices, and errors without their origin |
| `telemetry` | Reports measurements, steps of runs and log lines to K15, with the names of the contract and never with content |
| `servicetest` | An installation inside a test process, with real certificates and connections, and the browsers outside of it |
| `unittest` | A small unit inside a test, for libraries that work within the frame of a unit |
| `trial` | One call of an operation with a sample message, for tests that know only the contract |
| `containertest` | Programs that are not ours, in containers for tests: databases, the event transport, key stores |

A request passes these checks in this order; the first that fails gives the code.

| Check | Code |
|---|---|
| The component of the unit has started | `unavailable.starting` |
| The operation is in the contract | `invalid.not_found` |
| The caller has a certificate of the installation, or the proof of a caller from outside that the unit checks (`Provided.Outside`) | `forbidden.identity` |
| The caller is a consumer of the operation, or of the contract if the operation names none | `forbidden.edge` |
| Purpose, run and trace are there and well formed | `invalid.context` |
| The deadline has not passed | `unavailable.deadline` |
| The access token and its proof are valid | `forbidden.identity`; `halted.provider` if they cannot be checked, `unavailable.deadline` if that took too long; `unavailable.overloaded` if there is no place to remember the proof (K02 LLD 4.3) |
| No halt covers the call | `halted.halt`, `halted.halt_state` |
| A place is free | `unavailable.overloaded` |
| Parameters and body match the contract, and what `Request.Decode` reads is well-formed, such as a whole number without a fraction | `invalid.request` |
| The operation is built | `unavailable.not_built` |
| The component's own answer matches the contract | `internal.unexpected` |

The caller learns only the class and a reference. An `invalid.request` also names the field, and never repeats what was in it. Codes with `evidence: true` in the error catalogue go into the evidence chain through `Settings.Recorder` before the answer leaves, unless the handler has already written an entry; if that fails, the answer is `halted.evidence`. Operations that people need to see or end a halt are named in `Provided.DuringHalt`. A caller from outside without proof leaves only a line in the log, because otherwise anybody could fill the evidence chain. Whoever names no run, because they call from outside, learns it from the header `Mycelvion-Run`.

The work of a call ends a little before its deadline: a tenth of the time that was left when the call came, and at most 200 ms. So the caller still waits when the answer comes, and learns that the time was too short (`unavailable.deadline`). `Request.Call`, the context of the handler, the check of the token and all calls behind it have this earlier end. A handler that does not look at its context answers when it is ready. For a caller of `client` the code says whose time it was: `unavailable.deadline` when its own run had no more time, and the code of a failure of this provider (`Provider.Failure`) when the run had more and only the limit of the provider was over. The origin is the code of the provider in both cases, so that a provider that was too slow (`unavailable.deadline`), one that was full (`unavailable.overloaded`) and one that said nothing can be told apart.

A stream ends when its caller leaves, its deadline passes, the unit stops, or a halt covers the call: while it runs, the gate is asked every second. `WhileOpen` does the same for any other work that takes long. With `Events.StayAlive` it sends a sign of life while there is no news. A handler that does something it cannot undo before its stream begins calls `Request.TakeStream` first; otherwise it could find at its end that the unit has no place for another stream. A stream that fails after it has begun ends with the event `error`, if its contract has one; the reason is evidenced and logged like that of a refused call. If the operation reduces problems for its callers (`Forms`), the event is reduced in the same way. For the client it is an error of the provider, as if the call had been refused.

Every unit has one operation more than its component: `getUnitHealth` says whether the unit is ready, since when, and for which components it waits ([K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 5.6). The unit answers it as soon as it has its certificate, also while its component starts, during a halt and without the trust kernel. A condition of readiness (`Health.Add`) names a missing component through its error: a problem with a provider in it, as `client`, `go-store` and `go-trust` return them (`problem.WithProvider`).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `errors.reasons.v1` | 0.5 | the codes above |
| `k18.unit-health.v1` | 0.1 | provided for every unit (`unit.HealthContract`); no `unit.json` names it |
| `k15.telemetry.v1` | 0.19 | embedded: the names and values that may leave a unit |
| Interface catalogue, sections 2 to 5 | 1.9 | implemented |

## Run locally

Not a program. A service calls `unit.Main` with its `unit.Component`.

## Test

`go test ./...` in this directory; no containers. All connections in the tests are real TLS connections with ML-DSA-65 certificates.

## Configuration

Every unit reads these settings; `<KNN>` is the component number, e.g. `K13`.

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_INSTALLATION` | – | Name of the installation, part of every certificate |
| `MYCELVION_<KNN>_PROFILE` | – | Profile of the installation, e.g. `development`, `small`, `standard` |
| `MYCELVION_<KNN>_LISTEN` | `:8443` | Address of the contract listener |
| `MYCELVION_<KNN>_HEALTH_LISTEN` | `127.0.0.1:8081` | Address of the health listener; loopback only |
| `MYCELVION_<KNN>_K22_ADDRESS` | – | https address of K22 |
| `MYCELVION_<KNN>_K22_CREDENTIAL_FILE` | – | File with the single-use enrolment credential |
| `MYCELVION_<KNN>_K22_BUNDLE_KEY_FILE` | – | PEM file with the key that verifies the trust bundle |
| `MYCELVION_<KNN>_STATE_DIR` | none | Directory on a memory file system of this unit; keeps its certificate over a restart of the process |
| `MYCELVION_<KNN>_K15_COLLECTOR_ADDRESS` | none | https address of the collector of K15; without it nobody observes the unit, and its health report says so |
| `MYCELVION_<KNN>_TELEMETRY_INTERVAL` | `10s` | Longest time between two reports to the collector, 1 second to 1 minute |

A unit with an outer door (package `door`) reads these as well.

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_OUTSIDE_LISTEN` | `:8444` | Address of the listener for callers from outside |
| `MYCELVION_<KNN>_OUTSIDE_CERTIFICATE_FILE` | – | PEM file with the certificate for the outside, the ones above it, and its key. The unit reads it again every minute; its health report says when the certificate ends within 14 days or cannot be read |

## Operations

- `/livez`, `/readyz` and `/version` on the health listener; the program argument `-health` asks the running unit and ends with 0 or 1, for images without a shell.
- One log line per request: operation, caller, run, trace, status, duration, code and origin. Never content.
- An attribute whose name is not in the contract `k15.telemetry.v1` does not get into the log. The line names it in `left_out`. A new name is added to the contract first.
- Every unit reports to K15: `requests.duration` by operation, caller, code and what K15 does with the code (`alert`, from the error catalogue); `calls.duration` by provider, operation and code; `refusals`, what agents wanted and did not get, by agent and code; `ready`, `notices`, `certificate.remaining`, `clock.error`, `process.memory` and `process.tasks`; and each request and call as a step of its run. A unit adds its own measurements through `Base.Telemetry`. It leaves out a level that it does not know at the moment (`Gauge.Forget`), so that nobody takes an old one for the current one.
- A request of an agent that ends with an error counts as a refusal by itself. A unit that refuses inside an answer, such as K11 a declared action, says so with `Base.Telemetry.Refused`, with the tool and the type of the action.
- `clock.error` is the largest error that the clock of the machine can have, as the kernel says. It stays small as long as something sets the clock by a time server, and grows by a second in 33 minutes when nobody does.
- When the collector does not answer, the unit goes on. It keeps at most 5,000 steps and 5,000 lines, counts what it loses in `telemetry.lost`, and has a notice in its health report.
- A unit that lacks another component at its start waits for it, however long that takes, and says so in its health report and once a minute in its log. Only a refusal ends the start, such as a wrong certificate or a setting that is missing.
- `/readyz` says since when the unit is ready or not, all reasons why it is not, and which components it waits for. Other components learn the same over `k18.unit-health.v1`, but not the reasons. The unit looks at its conditions every ten seconds and whenever somebody asks.
- The unit does not count the requests that it refuses because it is still starting (`unavailable.starting`). The callers count them; otherwise every new start would look like a fault of the unit.
- When a part of the unit ends, the unit ends and names the part.
- `notices` in the health report are faults that need an administrator although the unit still does its work, e.g. a missing connection to the event transport.

## Security notes

- The caller's name comes from its certificate, never from a header.
- Limits: 1 MB per request, 256 requests and 256 streams at a time, 64 KB of headers and 16 KB per header; a unit can lower or raise the first three. A full unit refuses at once.
- An error answer names the field that does not fit, never its value. The cause stays in the log, where pseudonyms of people and e-mail addresses are covered.
- A companion lets in only the workloads that use its program and records everyone else. It tells the program the caller in the header `Mycelvion-Caller`, whatever the caller has written there. It is the only way to the program; whoever runs the program makes sure of that.
- `server.ListenPlain` is the only listener without TLS. It is for the calls of a program to its companion, at an address that nobody else reaches.
- Answers that are kept are asked for on the component's own account, never with the token of the person whose call needs them first, because others get them too.
- A client uses an answer only when it matches the provider's contract, and does not follow redirects. In a stream it checks every event and ends the stream when nothing comes for longer than the caller allows.
