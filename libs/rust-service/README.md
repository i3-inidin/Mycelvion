# rust-service

## Purpose

The frame every Rust component runs in, so that the rules of [ADR-0042](../../docs/decisions/ADR-0042.md) and the [interface catalogue](../../docs/02-interface-catalog.md) 3 to 5 exist once. It is the counterpart of [`go-service`](../go-service/README.md) and behaves the same. Consumers: `rust-trust`, K18.

| Part | What it does |
|---|---|
| `main`, `run`, `Component`, `Base` | Start, enrolment, the entrance for other components, parts beside the server, orderly end |
| `Settings` | Reads settings from the environment and reports all faults together |
| `Health` | Knows whether the unit is ready, since when, and why not |
| `Server`, `Provided`, `listen`, `Acceptors` | Serves contracts: checks each request, runs the handler, checks the answer |
| `Host`, `Base::listen` | A second listener for requests that belong to no contract, such as those a proxy passes on |
| `Visit`, `Accounts` | What a request leaves behind, whoever answers it: evidence of a refusal, measurement, step of its run, log line |
| `Client`, `Provider`, `Input`, `Events` | Calls another component by contract: context, answer check, error chain, at most one repeat, streams |
| `Telemetry`, `Counter`, `Gauge`, `Timer`, `Name` | Reports measurements, steps of runs and log lines to K15, with the names of the contract and never with content |
| `local_installation` | Components that call each other inside one test process, a collector that keeps what they report, and addresses that stay reserved for a unit until it has started (`Reserved`), and a unit that runs while a test looks at it (`run_while`); only with the feature `local-installation` |
| `local_container` | A program that is not ours, such as a database, in a container for as long as a test process runs; with the same feature |

A request passes these checks in this order; the first that fails gives the code.

| Check | Code |
|---|---|
| The component of the unit has started | `unavailable.starting` |
| The operation is in the contract | `invalid.not_found` |
| The caller has a certificate of the installation | `forbidden.identity` |
| The caller is a consumer of the operation, or of the contract if the operation names none | `forbidden.edge` |
| Purpose, run and trace are there and well formed | `invalid.context` |
| The deadline has not passed | `unavailable.deadline` |
| The access token and its proof are valid | `forbidden.identity`; `halted.provider` if they cannot be checked, `unavailable.deadline` if that took too long; `unavailable.overloaded` if there is no place to remember the proof (K02 LLD 4.3) |
| No halt covers the call | the code of the `Gate`, e.g. `halted.halt` |
| A place is free | `unavailable.overloaded` |
| Parameters and body match the contract, and no whole number that `Request::read` reads is written like `2.0` | `invalid.request` |
| The operation is built | `unavailable.not_built` |
| The component's own answer matches the contract | `internal.unexpected` |

The caller learns only the class and a reference. Codes with `evidence: true` in the error catalogue go to the `Recorder` before the answer leaves, unless the handler has already recorded them; if that fails, the answer is what the recorder returns, normally `halted.evidence`. Operations that also run during a halt are named with `Provided::during_halt`.

The work of a call ends a little before its deadline: a tenth of the time that was left when the call came, and at most 200 ms. So the caller still waits when the answer comes, and learns that the time was too short (`unavailable.deadline`). `Request::call`, the check of the token and all calls behind it have this earlier end. For a caller that uses `Client` the code says whose time it was: `unavailable.deadline` when its own run had no more time, and the code of a failure of this provider (`Provider::failing_as`) when the run had more and only the limit of the provider was over. The origin is the code of the provider in both cases, so that a provider that was too slow (`unavailable.deadline`), one that was full (`unavailable.overloaded`) and one that said nothing can be told apart.

Every unit has one operation more than its component: `getUnitHealth` says whether the unit is ready, since when, and for which components it waits ([K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 5.6). The unit answers it as soon as it has its certificate, also while its component starts, during a halt and without the trust kernel. A condition of readiness (`Health::add`) names a missing component through its error: a problem with a provider in it, as `Client`, `rust-store` and `rust-trust` return them (`Problem::with_provider`).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `errors.reasons.v1` | 0.5 | the codes above |
| `k18.unit-health.v1` | 0.1 | provided for every unit; no `unit.json` names it |
| `k15.telemetry.v1` | 0.19 | embedded: the names and values that may leave a unit, and what is said about each measurement |
| Interface catalogue, sections 2 to 5 | 1.8 | implemented |

## Run locally

Not a program. The `main` of a service calls `mycelvion_service::main` with its `Component`.

## Test

`cargo test --all-features` in this directory; no containers. All connections in the tests are real TLS connections with ML-DSA-65 certificates. `local_container` is tested where it is used, first in [`rust-store`](../rust-store/README.md).

## Configuration

Every unit reads these settings; `<KNN>` is the component number, e.g. `K18`. Durations have whole numbers and the units h, m, s and ms, e.g. `1m30s`.

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_INSTALLATION` | – | Name of the installation, part of every certificate |
| `MYCELVION_<KNN>_PROFILE` | – | Profile of the installation, e.g. `development`, `small`, `standard` |
| `MYCELVION_<KNN>_LISTEN` | `:8443` | Address of the contract listener |
| `MYCELVION_<KNN>_HEALTH_LISTEN` | `127.0.0.1:8081` | Address of the health listener; loopback only |
| `MYCELVION_<KNN>_K15_COLLECTOR_ADDRESS` | none | https address of the collector. Without it nobody observes the unit, and its health report says so |
| `MYCELVION_<KNN>_TELEMETRY_INTERVAL` | `10s` | Time between two reports to the collector, 1 second to 5 minutes |
| `MYCELVION_<KNN>_K22_ADDRESS` | – | https address of K22 |
| `MYCELVION_<KNN>_K22_CREDENTIAL_FILE` | – | File with the single-use enrolment credential |
| `MYCELVION_<KNN>_K22_BUNDLE_KEY_FILE` | – | PEM file with the key that verifies the trust bundle |
| `MYCELVION_<KNN>_STATE_DIR` | none | Directory on a memory file system of this unit; keeps its certificate over a restart of the process |

## Operations

- `/livez`, `/readyz` and `/version` on the health listener; the program argument `-health` asks the running unit and ends with 0 or 1, for images without a shell.
- Log lines are JSON on the standard output, one per request: operation, caller, run, trace, status, duration, code and origin. Never content.
- A field whose name is not in the contract `k15.telemetry.v1` does not get into the log. The line names it in `left_out`. A new name is added to the contract first.
- Every unit reports to K15: `requests.duration` by operation, caller, code and what K15 does with the code; `calls.duration` by operation, provider and code; `refusals`, what an agent wanted and did not get (a unit counts one that only it knows with `Telemetry::refused`); `ready`, `notices`, `certificate.remaining`, `process.memory` and `process.tasks`; and each request and call as a step of its run. A unit adds its own measurements through `Base::telemetry`. One that the contract names must be as the contract says; otherwise it does not leave the unit and counts in `telemetry.lost`.
- `clock.error` is missing: the system tells it only through a call that needs `unsafe` code, which this library does not contain.
- When the collector does not answer, the unit goes on. It keeps at most 5,000 steps and 5,000 lines, counts what it loses in `telemetry.lost`, and has a notice in its health report.
- A unit that lacks another component at its start waits for it, however long that takes, and says so in its health report and once a minute in its log. Only a refusal ends the start, such as a wrong certificate or a setting that is missing.
- `/readyz` says since when the unit is ready or not, all reasons why it is not, and which components it waits for. Other components learn the same over `k18.unit-health.v1`, but not the reasons. The unit looks at its conditions every ten seconds and whenever somebody asks.
- Two lines of the log say how far a start is: `answering other components`, when the unit has its certificate, and `ready`, when its component is there. A second listener takes requests only from then on. Until then everybody needs a certificate, also for operations that ask for none.
- The unit does not count the requests that it refuses because it is still starting (`unavailable.starting`). The callers count them; otherwise every new start would look like a fault of the unit.
- When a part of the unit ends or panics, the unit ends and names the part.
- `notices` in the health report are faults that need an administrator although the unit still does its work.
- At the end no new request begins; running ones get 20 seconds, then the parts of the unit end.

## Security notes

- The caller's name comes from its certificate, never from a header.
- Behind a second listener the certificate is all that is checked. Its `Host` decides who may send what, reads the call context, checks halts, has limits of its own, ends its work while the caller still waits (`in_time`), and accounts for each request.
- Limits: 1 MB per request, 256 requests at a time (`Server::with_places`), 1,024 connections, 64 KB of headers and 16 KB per header. A full unit refuses at once.
- An error answer names the field that does not fit, never its value. The cause stays in the log.
- Pseudonyms of people and e-mail addresses in a log line become `[person]`. Values of measurements and steps are names or references without spaces, at most 128 characters; everything else is counted as lost.
- The work of a request goes on to its end when the caller leaves or its deadline passes, so that nothing stops between two steps that belong together. It keeps its place until then.
- A client uses an answer only when it matches the provider's contract, and does not follow redirects. In a stream it checks every event and ends the stream when nothing comes for longer than the caller allows.
- Not built yet, because no Rust component needs it: streams on the server side, and calls with an access token.
