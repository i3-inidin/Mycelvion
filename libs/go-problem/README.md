# go-problem

## Purpose

The errors of the platform for Go: RFC 9457 problems with a stable code, the chain back to the origin of an error, and the error catalogue of each component ([interface catalogue](../../docs/02-interface-catalog.md) 5, [ADR-0042](../../docs/decisions/ADR-0042.md)). Consumers: every Go service and every client library.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` (`Problem`, `ProblemOrigin`, `ProblemHop`) | 0.4 | implemented |
| `errors.catalogue.v1` | 0.6 | read as generated JSON |
| `errors.reasons.v1` | 0.5 | embedded: `Shared` is the catalogue of a program without errors of its own |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers.

## Configuration

None.

## Operations

None. Callers log `Error()`, which holds the exact cause, together with the run ID.

## Security notes

- Only catalogued texts travel. The exact cause stays in the process, because it can hold internal addresses or rule names (uniform denial, interface catalogue 5).
- A problem can name the component whose failure it tells (`WithProvider`, `Lacking`), for the health of a unit. The name never travels with the problem.
- A code outside the catalogue never leaves the component; it becomes `internal.unexpected` and names the unknown code in the log.
- An answer that is no well-formed problem is an error of its own, never treated as success.
