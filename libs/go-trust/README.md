# go-trust

## Purpose

What every Go component needs from the trust kernel, so that failing closed exists once: evidence before effect ([I-03](../../docs/01-high-level-design.md)), the halt state ([K14 LLD](../../docs/components/K14-kill-switch/lld.md) 3.1), keys ([K18 LLD](../../docs/components/K18-keys-package-operations/lld.md) 4), tokens ([K02 LLD](../../docs/components/K02-identity/lld.md) 4 to 6) and decisions ([K03 LLD](../../docs/components/K03-access-decision/lld.md) 3). Consumers: every Go service.

| Package | What it does |
|---|---|
| `trust` | Connects a unit with the parts below, from its settings |
| `evidence` | Writes entries to K13 and returns their place in the chain; also records refusals for `go-service`, and finds the entries the component has written itself: in a run, by type and time, or what has been added since the last one |
| `lost` | Ends what the chain has a beginning of, but no end, because an instance has died or K13 did not answer |
| `halt` | Follows K14's state and decides from memory whether a call may start |
| `keys` | Signs with the keys of a purpose, gives verification keys, seals data with keys that K18 wraps and makes sealed data findable |
| `tokens` | Gets tokens for calls from K02, lets K01 ask for tokens in the name of people who sign in, and has the verification keys and the cut-off list for those of callers |
| `decision` | Asks K03 whether the person behind a call may do something |
| `catalogue` | Follows the catalogues of K03: purposes, data classes with the age their indexed rights may have, the classes of sensitivity labels, and what a scope can be about |
| `trusttest` | Stand-ins for K02, K03, K13, K14, K18 and the collector of K15 in tests, and units that run against them. The one for K03 decides as the test says, but denies what the purpose of a call rules out in every installation |
| `contracttest` | Checks that a unit fulfils every contract it provides, whether its operations are built or not |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | 0.11 | called |
| `k13.event-types.v1` | 0.82 | entries are checked with it before they are sent |
| `k14.halt.v1` | 0.9 | called |
| `k18.key-service.v1` | 0.8 | called |
| `k02.identity.v1` | 0.25 | called |
| `k03.decision.v1` | 0.19 | called |
| `k03.catalogues.v1` | 0.29 | read from K03; the shipped file is what the stand-in for K03 answers |
| `k13.errors.v1` | 0.3 | what the stand-in for K13 returns |
| `k18.errors.v1` | 0.4 | what the stand-in for K18 returns |
| `errors.reasons.v1` | 0.5 | errors `halted.evidence`, `halted.halt`, `halted.halt_state`, `halted.keys`, `halted.provider`, `forbidden.denied` |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. The stand-ins run in the test process behind real TLS connections.

## Configuration

`trust.Connect` reads the settings of the unit for each part it connects, with the prefix of the component (`MYCELVION_<KNN>_`):

| Setting | Meaning |
|---|---|
| `K02_ADDRESS`, `K03_ADDRESS`, `K13_ADDRESS`, `K14_ADDRESS`, `K18_ADDRESS` | Address of the component, `https://…` without a path |
| `ISSUER` | Issuer that access tokens must name |

## Operations

- A unit is ready only with a current halt state and a current list of revocations. Its health names K14, K02 and K03 as the components it waits for. K13, K14, K18 and K22 are ready without the list, because K02 needs them first.
- The follower logs every new version of the halt state, and once when it loses the stream. A list of revocations or catalogues that cannot be read is logged once.
- A unit that uses the catalogues of K03 is ready once it has read them. It asks every minute; those it has read stay in use while K03 does not answer.
- Verification keys are read again after a minute and used for at most five. While K18 does not answer, one call waits for it, and the next attempt comes two seconds after the last one has ended. The others go on with the keys they have.
- **A signature by an unknown key is not wrong yet:** after an emergency rotation K18 signs at once with a key that the set in memory does not have (K18 LLD 4.7). So check signatures of other components with `keys.Service.Published`; access tokens are checked like this anyway. It reads the keys once more before it refuses, and without an answer the error is `jose.ErrNoKeys`: halt then, and do not refuse.
- **Invented keys are no lever.** All calls together cause ten such looks in a second at most for each purpose, one after the other; whoever comes in between waits for the next one. A version that is older than one in the set was locked and is refused without a look.
- **Signing changes over by itself.** When K18 says that the key which a component names is halted or locked, `jose.SignCompact` and `jose.SignSet` sign once more with the key that is active now. While K18 has none, the component halts with `halted.keys`.
- **A locked key is in no key set.** `keys.Service.Past` lists the locked keys of a purpose and asks K18 whether it has made a signature, for the one component that signs with the purpose and only if its key rule says `confirm`. An answer `jose.ErrUnconfirmed` is no proof of a forgery.
- `keys.Service.KeySetSince` is for many signatures that are checked together, as K03 does with its policy sets, and for K02, which passes the keys on.

## Epochs of the evidence chain

After a loss K13 goes on in a new epoch, in which numbers begin again (K13 LLD 6.1). `evidence.Reader` has two kinds of reading, and the wrong one does harm:

- **`Since` and `After` read all epochs.** Take one of them when an entry holds by itself and you compare your own identifiers or the order of steps, such as K03 with policy sets. With `Each`, what was proven before the loss would count no more.
- **`Each` and `OfRun` read only the current epoch.** Take them when you tell entries apart by their numbers, because two epochs have the same ones, or when you conclude something from an entry that is missing, because it can be lost. K05 would otherwise say that nobody got an answer to a question whose end was lost.
- **`Epoch` says which epoch takes entries now.** A database from the same backup as the chain fits what is left of it. Whoever must not go on then, as K19 with its tokens, keeps this number in the database and compares it at the start.

The table in the [K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 5.1 says for every component which one is right and why. A component that is new there gets a row.

## An entry of somebody else

Some types are exact in the catalogue (K13 LLD 2.2): a component acts upon their entries, so only the units that the catalogue names may write them. K13 refuses all others, and `evidence.Reader` looks again. When an entry of such a type has another source, every way of reading ends with `evidence.ErrWriter`, and none of the entries in that answer is given back. The error names the number, the epoch, the source and the hash. Do not go around it: keep the unit closed, or the last state, and log the error. What administrators do is in the [README of `k13-acceptor`](../../services/k13-acceptor/README.md#operations).

`Stored.Source` has the whole name, `spiffe://<installation>/<workload>`. In tests `Chain.Forge` keeps an entry that K13 would refuse.

## Versions of an entry

Entries stay for good, and their types change. `Stored.Version` is the version with which an entry was written. Whoever acts upon entries reads every version up to the next one of the catalogue, which a unit of the next release writes while an installation is updated. When a type gets a next version, look at every component that reads it, in the same release. A version newer than that ends the reading with `evidence.ErrVersion`, in the same way as a wrong writer: a later release has written the entry.

A component that keeps an entry in its database until K13 takes it also keeps the version of the type (`Entry.Version`), and gives it to `Write` every time. After an update the content is still that of the older version, and K13 knows a repeat only when it says the same. Such an entry was checked when it was made; the library sends it without checking it against its own catalogue again, and K13 decides. Without a version the entry has the current one. In tests `Chain.Accept` lets the chain take another version, and the statement `trusttest.Aged` gives one to every entry that waits.

## Security notes

- An entry counts only when K13 has confirmed it within two seconds. Otherwise the answer is `halted.evidence`, and the component takes no effect. Nothing is kept to be written later.
- When K13 refuses a component as a writer, that is a halt too: the component cannot give evidence.
- Until the first halt state, and 30 seconds after the last confirmed one, every call halts. A state older than the known one is not a confirmation, because it could lack a halt.
- A halt names its scope and identifier only in the log. The caller learns that it is halted, not why.
- K18 gets a hash, the external μ or a short statement, never the content. Every signature is verified before it is used.
- Data keys stay in memory for at most five minutes. Sealed data opens only at the place it was sealed for.
- The token of a person goes only where a contract takes one. K18 gets it only for the person's own rings.
- The key that tokens are bound to is made at the start and never leaves the memory of the unit.
- A denial of K03 is recorded by K03; the refusal carries that entry and gets no second one.
- `trusttest` and `contracttest` are only for tests; no service imports them outside of test files.
