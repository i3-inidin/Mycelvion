# k12-experience

## Purpose

Records what runs have shown and gives back what helps with a task. Design: [HLD](../../docs/components/K12-learning-loop/hld.md), [LLD](../../docs/components/K12-learning-loop/lld.md).

Built so far: run records of the components, the feedback of a person about the result of their own run, and the personal store, in which a person keeps what the assistant shall remember for them and from which the assistant recalls it. Every other operation answers `k12.unavailable.not_built`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k12.experience.v1` | 0.6 | provided: `recordRun`, `addFeedback`, `recall`, `listMyMemory`, `addInstruction`, `changeMyEntry`, `deleteMyEntry`, `runsReport`, `exportRuns` |
| `k12.events.v1` | 0.2 | published |
| `k02.identity.v1` | 0.27 | called: `getFacts`, once a week for everybody with a personal store, and before the store of somebody who has left is destroyed; tokens through [go-trust](../../libs/go-trust/README.md) |
| `k03.decision.v1`, `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |
| `k09.retrieval.v1` | 0.14 | called: `listDeletions` |
| `k02.events.v1` | 0.3 | followed: people who have left, and who is back |
| `k09.events.v1` | 0.3 | followed: deleted originals and invalidated statements |
| `k17.privacy.v1`, `k17.events.v1` | 0.5, 0.2 | requests of people and legal holds, through [go-privacy](../../libs/go-privacy/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K18, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL in a container. K02, K03, K13 and K18 are stand-ins. One test checks every operation of the contracts. The speed that LLD 5 promises is measured as well, but only without the race detector (`-race`), which makes everything several times slower; CI always uses it. Measured once on a CI runner, with all stand-ins on the same machine: 345 runs a second (promised: 200); 95 of 100 recalls from a full store took 12 ms (promised: 100 ms).

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K12_`, and:

| Setting | Default | Meaning |
|---|---|---|
| `MYCELVION_K12_FACTS_ADDRESS` | `K02_ADDRESS` | Address of K02's directory, if the installation runs it apart |
| `MYCELVION_K12_K09_ADDRESS` | – | Address of K09, whose deletion log the unit reads |
| `MYCELVION_K12_K17_ADDRESS` | – | Address of K17, which has the requests of people and the legal holds |
| `MYCELVION_K12_REPORT_PEOPLE` | 5 | How many people have to be behind a figure in a report; at least 5, at most 1,000 |

## Operations

Health as in every unit. One log line per request, without content. Notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `hash keys` | K18 does not answer. Runs are still recorded for people whom the unit knows already |
| `events` | The event transport does not answer, or a deletion could not be handled. It waits and is tried again |
| `data requests` | A request of a person could not be carried out or confirmed. It waits and is tried again |
| `retention` | For two days the unit could not delete what it may not keep any longer, normally every night at 2:00 UTC. The log says why. When it says that the end of a ring is not proven yet, K18 has accepted it and cannot finish: look at the health of K18, its key store and K13. Nothing else is to do |
| `lost rings` | So many people have left whose personal store stays, because K18 does not know its key. See below |
| `unknown people` | K02 does not know that many people who have a personal store, or does not say clearly whether they have left. See below |
| `deletions` | For two days the unit could not compare its records with the deletion log of K09, normally every night at 2:00 UTC |

What the callers get when something is missing:

| Missing | Effect |
|---|---|
| K13 | Nothing is recorded: `k12.halted.evidence`. Deletions wait, because each is proven first |
| K03 | Nobody gets into a personal store: `k12.halted.provider`. Recording goes on |
| K18 | The first record of an area or of a person in a year, and a correction, are refused, and personal stores stay closed: `k12.halted.keys`. A recall names every level that it could not look up. A person can still delete an entry, and all other runs are recorded. The personal store of somebody who has left stays until the evidence chain has the end of their ring |
| K09 | Nothing for callers. Deletions wait |
| K02 | No personal store of somebody who has left is destroyed |
| K17 | Nothing for callers. Nothing personal is deleted, because nobody can say whether a legal hold keeps it |
| Database | Every operation answers `k12.unavailable.provider` |

After a restore of its database and that of K02, start this unit only when K02 has finished its first complete comparison with the IDM. Until then K02 can call people gone who have returned since the backup, and the unit would destroy their personal stores (LLD 8).

**`lost rings`:** a restore of K18 has lost the key of the store. The unit asks again every night, and everything else goes on.

1. Look for a later backup of K18 that has the key, database and key store together. Once K18 is put back to it, the unit has the ring destroyed the next night and deletes the store.
2. Only if there is no such backup and never will be, an administrator deletes the row of the person in `personal.store` (K18 LLD 6.2). The people are those in `personal.leaver` whose key in `personal.store` K18 does not have.

**`unknown people`:** the unit destroys nothing because K02 does not know somebody, and it asks again every night. If K02 knows them but its answer is not clear, look at the state of these people in K02. Its clock can also have been ahead when they left: then it names a time that has not come yet, and nothing is destroyed until 30 days after it. Check the clock of its database first. If that time is too far away, the data protection officer can open an erasure for the person (K17 LLD 3): it ends the store like everything else that the person has, and K02 sets a new cut-off. This is not possible for somebody whom K02 calls `erased` already; their store waits for that time. Otherwise usually K02 has an older database than this unit, because only one of them was put back from a backup.

1. Find out whether that is so, and put K02 back to a state that is at least as new as that of this unit (K18 LLD 6.2). A new import from the IDM does not help: whoever K02 does not know gets a new pseudonym, and their old store stays closed for everybody.
2. If the people are gone for good, their stores stay. Nobody can open them, but they are still personal data. No operation ends them yet (LLD 7, L12-7): tell the data protection officer.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- Person, agent and area come from the token, never from the request. The sender of a record is the component in the certificate, and what it can say about a run is fixed for each component.
- The database has keyed hashes instead of people, and what a person writes is sealed by K18. A run record has codes and references, never content.
- **Personal store (I-13):** what a person keeps is sealed with a data key that K18 unwraps only for a request with this person's token. An administrator with the whole database cannot read it, and neither can K12 on its own. The unit keeps no unwrapped key and never logs an entry. K03 decides about every access, and its decision is the proof.
- What K09 deletes goes from the run records as well, with the corrections people gave to these runs (I-09): with the event at once, and again with the nightly comparison. A statement that was only rejected or replaced is not deleted: its reference and the corrections stay until its source is deleted.
- **Requests of people:** K17 fetches the run records of a person who asks for access, and only for a request that it has sent. It never gets the entries of the personal store, only their number. After an erasure the run records are numbers without person, agent, run, time and references, and nothing leads back to the person.
- **End of retention:** run records go after 13 months, and the personal store of a person 30 days after they have left, together with their ring in K18. Before something of a person goes, K17 is asked for legal holds, and the deletion is proven. Before a personal store goes, K02 has to say that its person is still gone and has been for 30 days: an event can be old, and a destroyed ring cannot be restored.
- A report has numbers only, and none that fewer than five people are behind (I-12). A person who has different hashes in two years counts once.
- Only the person themself can give feedback, and only about their own run. Nobody learns whether there is a run of somebody else.
