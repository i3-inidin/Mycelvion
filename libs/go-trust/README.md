# go-trust

## Purpose

What every Go component needs from the trust kernel, so that failing closed exists once: evidence before effect ([I-03](../../docs/01-high-level-design.md)) and the halt state ([K14 LLD](../../docs/components/K14-kill-switch/lld.md) 3.1). Consumers: every Go service.

| Package | What it does |
|---|---|
| `evidence` | Writes entries to K13 and returns their place in the chain; also records refusals for `go-service` |
| `halt` | Follows K14's state and decides from memory whether a call may start |
| `trusttest` | Stand-ins for K13 and K14 in tests; they serve the real contracts and check what they get |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | 0.2 | called |
| `k13.event-types.v1` | 0.34 | entries are checked with it before they are sent |
| `k14.halt.v1` | 0.3 | called |
| `errors.reasons.v1` | 0.4 | errors `halted.evidence`, `halted.halt`, `halted.halt_state` |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. The stand-ins run in the test process behind real TLS connections.

## Configuration

None; the service passes addresses and catalogue.

## Operations

- `halt.Follower.Current` is a condition for the readiness of a unit: without a halt state it is not ready.
- The follower logs every new version of the state, and once when it loses the stream.

## Security notes

- An entry counts only when K13 has confirmed it within two seconds. Otherwise the answer is `halted.evidence`, and the component takes no effect. Nothing is kept to be written later.
- When K13 refuses a component as a writer, that is a halt too: the component cannot give evidence.
- Until the first halt state, and 30 seconds after the last confirmed one, every call halts. A state older than the known one is not a confirmation, because it could lack a halt.
- A halt names its scope and identifier only in the log. The caller learns that it is halted, not why.
- `trusttest` is only for tests; no service imports it outside of test files.
