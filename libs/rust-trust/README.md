# rust-trust

## Purpose

What a Rust component needs from the trust kernel, so that failing closed exists once: evidence before effect ([I-03](../../docs/01-high-level-design.md)), the halt state ([K14 LLD](../../docs/components/K14-kill-switch/lld.md) 3.1), revocations and the age of verification keys ([K02 LLD](../../docs/components/K02-identity/lld.md) 4.3). It is the counterpart of [`go-trust`](../go-trust/README.md) and behaves the same. Consumers: K18 and K20.

| Part | What it does |
|---|---|
| `Kernel` | Connects a unit with the parts below, from its settings |
| `evidence` | Writes entries to K13 and returns their place in the chain; also records refusals for `rust-service`. `Reader` finds the entries of a type that the units of the component have written since a time, over all epochs and with the unit of each, for a component whose database was put back |
| `halt` | Follows K14's state and decides from memory whether a call may start |
| `revocations` | Follows K02's cut-off list, with which `rust-callctx` checks access tokens |
| `keys` | Keeps the verification keys of K18 for the purposes that a component names; data keys that K18 wraps and opens, with which a component seals its data and finds sealed values by an index |
| `local_kernel` | Stand-ins for K02, K13, K14 and K18 in tests; only with the feature `local-kernel` |

Not here, because no Rust component needs it: decisions of K03, signatures of K18, data keys under the ring of a person, several entries in one request, and personal parts of entries. There is no source of access tokens either, so an entry is written on the component's own account; with the token of a person or agent in the call, writing is refused as a defect instead of losing who was behind it.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | 0.10 | called |
| `k13.event-types.v1` | 0.64 | entries are checked with it before they are sent |
| `k14.halt.v1` | 0.6 | called |
| `k02.identity.v1` | 0.25 | called |
| `k18.key-service.v1` | 0.6 | called |
| `errors.reasons.v1` | 0.5 | errors `halted.evidence`, `halted.halt`, `halted.halt_state`, `halted.keys`, `internal.bad_response`, `internal.unexpected` |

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
- Verification keys are read when somebody needs them and again after one minute. After a failure nobody asks K18 for two seconds. While somebody asks, the others go on with the keys they have.
- A signature by an unknown key is not wrong yet: after an emergency rotation K18 signs at once with a key that the set in memory does not have. When `KeySet::may_lack` says so, get newer keys with `Keys::since` before you refuse. An error there is a halt and no refusal.
- K18 is asked for a data key each time a component wants one. The component keeps the open key, at most five minutes, and asks again by itself; the key says whether it still works.

## Security notes

- What `Reader` finds is everything or an error, never a part.
- Some types are exact in the catalogue ([K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 2.2): a component acts upon their entries, so only the units that the catalogue names may write them. K13 refuses all others, and `Reader` looks again. When somebody else has written one, nothing is given back, and the answer is `halted.evidence` with `evidence::Foreign` as its reason: number, epoch, type, source and hash of the entry. The same happens with a version of a type that this release does not know, because a later one has written the entry; the next version of the catalogue is known. Ask `Foreign::behind` before you take the code for a K13 that does not answer; this is an answer. In tests `Chain::forge` keeps an entry that K13 would refuse.
- An entry counts only when K13 has confirmed it within two seconds. Otherwise the answer is `halted.evidence`, and the component takes no effect. Nothing is kept to be written later.
- When K13 refuses a component as a writer, that is a halt too: the component cannot give evidence.
- Until the first halt state, and 30 seconds after the last confirmed one, every call halts. A state older than the known one is not a confirmation, because it could lack a halt.
- `Follower::halted` lists what is halted in a scope by the last known state, however old, for a component that has to keep something halted by itself (K18 its keys).
- A halt names its scope and identifier only in the log. The caller learns that it is halted, not why.
- A list of revocations older than one minute decides nothing: tokens can then not be checked, and the call halts.
- A key set counts for at most five minutes after it was asked for; then the call halts with `halted.keys`, because a key in it could be locked meanwhile.
- Anybody can invent the name of a key. All calls together cause ten looks for newer keys in a second at most for each purpose, one after the other, and a version that is older than one in the set was locked and is no reason to look.
- A data key does nothing any more five minutes after K18 was asked for it, or earlier when K18 says so, and its memory is cleared when it ends. The answer of K18 passes through the buffers of the connection, which are not cleared.
- Sealed data opens only at the place it was sealed for, and a wrapped key only with its binding. An index needs a data key of its own, because whoever has the key can try texts.
- When K18 is silent or the key is halted, there is no data key and the call halts with `halted.keys`.
- `local_kernel` is only for tests; no service switches the feature on outside of them.
