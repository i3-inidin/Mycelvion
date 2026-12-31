# rust-trust

## Purpose

What a Rust component needs from the trust kernel, so that failing closed exists once: evidence before effect ([I-03](../../docs/01-high-level-design.md)), the halt state ([K14 LLD](../../docs/components/K14-kill-switch/lld.md) 3.1), revocations and the age of verification keys ([K02 LLD](../../docs/components/K02-identity/lld.md) 4.3). It is the counterpart of [`go-trust`](../go-trust/README.md) and behaves the same. Consumer: K18, later K20.

| Part | What it does |
|---|---|
| `Kernel` | Connects a unit with the parts below, from its settings |
| `evidence` | Writes entries to K13 and returns their place in the chain; also records refusals for `rust-service` |
| `halt` | Follows K14's state and decides from memory whether a call may start |
| `revocations` | Follows K02's cut-off list, with which `rust-callctx` checks access tokens |
| `keys` | Keeps the verification keys of K18 for the purposes that a component names |
| `local_kernel` | Stand-ins for K02, K13, K14 and K18 in tests; only with the feature `local-kernel` |

Not here, because no Rust component needs it: decisions of K03, signatures and data keys of K18, several entries in one request, and personal parts of entries. There is no source of access tokens either, so an entry is written on the component's own account; with the token of a person or agent in the call, writing is refused as a defect instead of losing who was behind it.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | 0.10 | called |
| `k13.event-types.v1` | 0.50 | entries are checked with it before they are sent |
| `k14.halt.v1` | 0.6 | called |
| `k02.identity.v1` | 0.25 | called |
| `k18.key-service.v1` | 0.6 | called |
| `errors.reasons.v1` | 0.5 | errors `halted.evidence`, `halted.halt`, `halted.halt_state`, `halted.keys`, `internal.unexpected` |

## Run locally

Not a program.

## Test

`cargo test --all-features` in this directory; no containers. The stand-ins run in the test process behind real TLS connections.

## Configuration

`Kernel` reads the setting of each part it connects, with the prefix of the component (`MYCELVION_<KNN>_`):

| Setting | Meaning |
|---|---|
| `K02_ADDRESS`, `K13_ADDRESS`, `K14_ADDRESS`, `K18_ADDRESS` | Address of the component, `https://…` without a path |

## Operations

- A unit is ready only with a current halt state and a current list of revocations. Its health names K14 and K02 as the components it waits for. For K13, K14, K18 and K22 their absence is only a notice in the health report, because K02 or K14 needs them first.
- The follower logs every new version of the halt state, and once when it loses the stream. A list of revocations and a key set that cannot be read are logged once.
- Verification keys are read when somebody needs them and again after one minute. After a failure nobody asks K18 for two seconds.

## Security notes

- An entry counts only when K13 has confirmed it within two seconds. Otherwise the answer is `halted.evidence`, and the component takes no effect. Nothing is kept to be written later.
- When K13 refuses a component as a writer, that is a halt too: the component cannot give evidence.
- Until the first halt state, and 30 seconds after the last confirmed one, every call halts. A state older than the known one is not a confirmation, because it could lack a halt.
- `Follower::halted` lists what is halted in a scope by the last known state, however old, for a component that has to keep something halted by itself (K18 its keys).
- A halt names its scope and identifier only in the log. The caller learns that it is halted, not why.
- A list of revocations older than one minute decides nothing: tokens can then not be checked, and the call halts.
- A key set counts for at most five minutes after it was asked for; then the call halts with `halted.keys`, because a key in it could be locked meanwhile.
- `local_kernel` is only for tests; no service switches the feature on outside of them.
