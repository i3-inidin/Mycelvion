# ts-problem

## Purpose

The errors of the platform for TypeScript, as [`go-problem`](../go-problem/README.md) has them for Go: RFC 9457 problems with a stable code, the chain back to the origin of an error, and the error catalogue of each component ([interface catalogue](../../docs/02-interface-catalog.md) 5, [ADR-0042](../../docs/decisions/ADR-0042.md)). Consumers: `k01-web`, which reads the errors of K01 in the browser, and `k01-teams`, which reads those of K02 and K05 and creates its own.

It has no dependencies and uses only what both a browser and Node.js have.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` (`Problem`, `ProblemOrigin`, `ProblemHop`) | 0.4 | implemented |
| `errors.catalogue.v1` | 0.6 | read as generated JSON; a test compares its keys with those in the code |
| `errors.reasons.v1` | 0.5 | embedded: `Catalogue.shared` is the catalogue of a program without errors of its own |

## Run locally

Not a program.

## Test

`tools/ci/check-typescript.sh libs/ts-problem` runs every check; `node --test` in this directory runs only the tests. No containers.

## Configuration

None.

## Operations

None. Callers log the `message` of a problem, which holds the exact cause, together with the run ID.

## Security notes

- Only `body` travels, also through `JSON.stringify`. The exact cause stays in the process, because it can hold internal addresses or rule names (uniform denial, interface catalogue 5).
- A code outside the catalogue never leaves the component; it becomes `internal.unexpected` and names the unknown code in the log.
- An answer that is no well-formed problem is an error of its own (`NotAProblem`), never treated as success. Every field that the contract knows is checked.
- A person reads the text for `person_message`, never `title`, `detail` or `admin_message`.
