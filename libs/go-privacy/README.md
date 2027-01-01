# go-privacy

## Purpose

What every component that keeps data of people does the same way towards K17 ([K17 LLD](../../docs/components/K17-codetermination-privacy/lld.md) 3.2): take the requests of people from the events, keep them in its own database, ask for legal holds before anything is deleted, act, and confirm until K17 has the result. Consumers: the holders in [`k17.holders.v1`](../../contracts/k17-holders.yaml), first `k16-budget`, then the units of K01, K02, K05, K09, K12 and K13 that keep data of people; `k17-privacy` for the registry and its tests.

| Package | What it does |
|---|---|
| `privacy` | Follows the requests, carries them out with the duties of the component, confirms them |
| `holders` | The registry of the components that keep data of people, and of those that no request asks, with the reason |
| `privacytest` | Stand-in for K17, the cases that every holder passes, and a simulated holder as an example |

### What a component brings

1. An entry under `holders` in `contracts/k17-holders.yaml`, and `mycelvion.k17.requests` of `k17.events.v1` under `follows` in its `unit.json`.
2. The tables of the library beside its own: `store.Open(ctx, base, migrations, "", privacy.Tables())`.
3. Its duties, one for each kind of request, and in its `Build`:

   ```go
   calls := kernel.Client(privacy.Provider(base.Settings.Address("K17_ADDRESS")))
   holder, err := privacy.Follow(base, privacy.Parts{
       Calls: calls, Database: database, Bus: bus, Own: api.Budget,
   }, privacy.Duties{Access: …, Erasure: …, Rectification: …, Objection: …})
   ```

4. The operation from which K17 gets the data of a person, under `GET /v1/data-requests/{request}/…` in the contract of the component. `Holder.Person` says in its handler whose data it is, and refuses every other call.
5. Before it deletes data of a person at the end of retention: `privacy.NewHolds(workload, calls)` and `Holds.Keep`.
6. The gate `holder.Complete(halts)` for the calls of the unit, so that nobody gets an answer from a database that came back from a backup before the erasures since then are carried out again. The duties must not wait for this gate, because they open it.
7. A test that runs `privacytest.Check` against the unit. A component that cannot look for everything about a person says so there (`LeavesOpen`): each of its erasures then has to end as `partial` with a note.

K01 also gives `Parts.Ended`: the library calls it for the end of every request of somebody, so that K01 can tell the person. No other component does.

### Duties

A duty runs in one transaction with what the library notes about the request, so what it changes in the database happens exactly once. What it does elsewhere, such as an entry in the evidence chain, can happen again after a failure. It returns one of these answers:

| Answer | Meaning |
|---|---|
| `Done(proof)` | All of it is done; the proof has evidence entries and destruction certificates |
| `NothingHeld()` | There is nothing about the person |
| `HandsOver()` | Only for access: there is data, and K17 can fetch it now |
| `LeavesOpen(note, proof, objects…)` | The controller decides about the rest. The note is a fixed text without content or names. A step that erases something and ends like this has a proof of it; otherwise K17 does not learn that something had come back with a backup |
| `….Noting(note)` | Any of these answers with a note about what the component leaves out, e.g. where it could not look |
| `GoesOn(then, proof)` | There is more to do, now or later; the proofs of all steps are confirmed together |

K17 asks for an erasure a second time when K02 has erased the person only after the component had confirmed. The duty runs once more then and erases what has come since; the confirmation has the proofs of both times, each once. Every asking has a number, which the library names to K17, so that a late confirmation never counts for a new asking.

A step has 25 seconds. An error leaves the request as it was; the same step comes again after five seconds.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k17.privacy.v1` | 0.12 | `confirm`, `checkRequest`, `checkLegalHolds` and `listErasures` called |
| `k17.events.v1` | 0.4 | `k17.request.opened`, `resumed`, `completed` and `rejected` followed |
| `k17.holders.v1` | 0.7 | registry, part of the program |
| `k15.telemetry.v1` | 0.19 | `data-requests.waiting`, `data-requests.confirmed` |

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-privacy`. The tests start the servers pinned in `storetest` and `eventstest` with Docker.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_K17_ADDRESS` | – | Address of `k17-privacy`; the unit reads it and makes the client |

The unit also has the settings of [go-store](../go-store/README.md) and [go-events](../go-events/README.md).

## Operations

- Health notice `data requests`: how many requests the component has tried in vain, since when, and the last reason. The unit still does its work.
- Without an answer of K17 nothing is deleted. The request waits in the database and is tried again every five seconds; one that fails does not hold up the others.
- A request that K17 sends again is confirmed again with the same result; only a new round (`k17.request.resumed`) makes the component act again. Several instances of a unit share the work.
- A request goes 30 days after K17 has said that it is complete, or as soon as the controller refuses it. K17 fetches exports for seven days after the end.
- Log lines and measurements name requests by their identifier and never the person.
- **After a restore of the database** (K17 LLD 3.6) the library asks K17 at the start which erasures the component has confirmed, and calls the duty again for those that the database does not know. Until K17 has answered it begins no request. It also notices within a minute that the database was put back while the unit runs, unless the backup is not even a minute old. What is missing then it finds at the latest after an hour, because a running unit asks K17 every hour. If K17 does not answer that question, the unit goes on and asks again every minute; one log line says so.
- **Before every step** the library asks K17 whether the request still counts, because one that came back with a backup can have been refused since. An old event of a refused request can come again too, and is new for the component, which has dropped the request. One that was refused is dropped, with a log line. One that K17 does not know waits and stands in the health report as `data requests`.
- `erasures from before a restore: <reason>` in the health report says what is left, or that K17 does not answer. With the gate the unit is not ready then and refuses every call with `halted.provider`; without it this is only a notice. What a legal hold keeps, or what a duty looks at once more later, closes nothing.
- A log line says how many erasures are repeated, and for which one a legal hold is in force. The library asks for such a hold again every hour. K17 learns of a repetition only if a duty has found something, or if there is a hold.
- **Order of an update** that brings the repetition: K13, because it has to know the change `repeated` of `k17.request`, then K17, then the holders. A holder that is newer than K17 gets no list and says so in its health report. **It begins no request at all then, also no new one,** until K17 is updated; with the gate it stays closed. An instance of the version before leaves repetitions to the new ones.

## Security notes

- The unit does not start when its component is missing in the registry, lacks a duty, or does not give the export that the registry names. K17 would otherwise wait for it, or a person would not get their data.
- The answer about legal holds is used for one step and never kept. A step that is under way when a hold begins still ends.
- All calls to K17 are on the component's own account with the purpose `system.data-requests`; the certificate names the holder.
- The table `privacy_request` has the pseudonym of the person and the kind of the request, and no content.
