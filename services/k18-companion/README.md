# k18-companion

## Purpose

Stands before a program that is not ours, such as a search engine or an object store. Most of these programs know no certificates with ML-DSA, and the installation allows no others ([K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 5.1). The companion has the certificate of the program, e.g. `k09-search`, lets in only the units that use it, and passes their requests on. In the other direction it passes the calls of the program on, to the workloads named for it. One companion serves one program.

The work is done by the package `companion` of [go-service](../../libs/go-service/README.md); this unit gives it settings, evidence and health.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md): the entry `system.refused` for everyone who may not use the program |

What the program answers is no contract of ours. The unit that uses the program knows its interface. Calls of the program have the purpose `system.program-call` (`k03.catalogues.v1`).

## Run locally

The unit runs in a container with the other units of an installation, in front of a program that only it can reach. It needs K22; it needs K13 only to refuse somebody.

## Test

`go test ./...` in this directory; no containers. The tests run the whole unit in front of a program in the test process.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K18_PROGRAM` | – | Name in the certificate of the program, e.g. `k09-search` |

All other settings have the prefix of the component the program belongs to, e.g. `MYCELVION_K09_`: the settings of every unit ([go-service](../../libs/go-service/README.md)), `K13_ADDRESS`, and these:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_PROGRAM_ADDRESS` | – | `host:port` of the program |
| `MYCELVION_<KNN>_PROGRAM_CALLERS` | – | Workloads that use the program, separated by commas |
| `MYCELVION_<KNN>_PROGRAM_HEALTH` | – | Path that answers without a server error while the program works |
| `MYCELVION_<KNN>_PROGRAM_PATHS` | none | Paths that the program answers elsewhere, as `<path>=<host:port>`, separated by commas. The longest path with which a request begins counts |
| `MYCELVION_<KNN>_PROGRAM_REACHES` | none | Workloads that the program calls, separated by commas |
| `MYCELVION_<KNN>_<WORKLOAD>_ADDRESS` | – | https address of each of them, e.g. `K15_METRICS_ADDRESS` |
| `MYCELVION_<KNN>_PROGRAM_OUTBOUND_LISTEN` | – | `host:port` where the companion takes the calls of the program; needed when it calls somebody. An address for everyone, such as `0.0.0.0`, ends the start |
| `MYCELVION_<KNN>_PROGRAM_IN_FLIGHT` | `64` | Requests at a time, in each direction |
| `MYCELVION_<KNN>_PROGRAM_BODY_MB` | `64` | Largest request |
| `MYCELVION_<KNN>_PROGRAM_TIME` | `2m` | Longest request |

## Operations

The companion asks the program over HTTP/1.1, and for calls of gRPC (content type `application/grpc`) over HTTP/2. Such a program needs a path for its health at which it answers HTTP/1.1.

Health as in every unit; the unit is ready while its program answers. A request that is not passed on leaves a line in the log with caller, provider, code and reason. A full companion refuses at once with `unavailable.overloaded`; a program or a provider that does not answer is `unavailable.provider`. The companion repeats nothing; whether a call is worth another try is for the program to say.

A program asks for `http://<address of the listener>/<workload>/<path>` and gets the answer of `https://<workload>/<path>`. The measurement `requests.duration` counts what the program was asked, `calls.duration` what it asked for.

## Security notes

- The program learns who calls from the header `Mycelvion-Caller`, which the companion fills from the certificate of the caller. Whoever runs the program makes sure that only the companion reaches it.
- Everyone who is not a user is refused, and the refusal is in the evidence chain. If it cannot be recorded, the answer is a halt.
- Whoever reaches the listener for the program calls with its certificate. It therefore has an address that leads only to the program, and it lets nobody through to a workload that is not named; such a wish is recorded like a stranger at the entrance.
- The companion reads no content and changes none. It sets `Mycelvion-Caller` on the way in and the call context (interface catalogue 3) on the way out, and removes the headers that belong to one connection.
