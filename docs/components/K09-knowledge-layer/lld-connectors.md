# K09 Knowledge layer: low-level design, part 2: connectors

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.3 (the adapter for a directory of files 2.1; before: syncs of sources without tokens and long syncs 3, what is tried again and what is not 4, health 5) |
| **Part 1** | [lld.md](lld.md), above all 2.4 (setting up a source), 3.1 (ingest), 3.2 (rights per standard) and 3.4 (deletion) |
| **Contracts** | [`k09-connector.openapi.yaml`](../../../contracts/k09-connector.openapi.yaml), which every worker answers; [`k09-ingest.openapi.yaml`](../../../contracts/k09-ingest.openapi.yaml), which it calls |
| **Decisions** | [ADR-0003](../../decisions/ADR-0003.md), [ADR-0015](../../decisions/ADR-0015.md), [ADR-0035](../../decisions/ADR-0035.md), [ADR-0037](../../decisions/ADR-0037.md), [ADR-0044](../../decisions/ADR-0044.md) |

A connector worker brings the items of one source to K09 and keeps them as they are there. This part says what every worker does, whatever its source is, and what only the adapter of a standard knows.

---

## 1. One worker, one source

Every configured source has a deployment of its own. The workload name in its certificate, `k09-connector-<name>`, is the one that the source names as its connector. All sources of a standard use the same image; the installation gives each deployment its name.

| What | Where it is |
|---|---|
| Area, rights mode, mapping, labels, writers, stopped or not | K09, set by an administrator (part 1, 2.4) |
| Address of the source, timetable, limits | Configuration of the deployment |
| Credentials for the source | Secrets of K18; the worker holds them in memory only |
| How far the last sync came | K09, as `SyncState`. A worker keeps nothing that outlives it |

**What a worker asks K09**, always with its certificate and the purpose `system.ingest`:

| Operation | When |
|---|---|
| `getOwnSource` | Before every sync: which source is mine, is it stopped, when was it changed |
| `getSyncState`, `putSyncState` | Before and after a sync |
| `listItems` | At the beginning of a full sync: what K09 has, and in which version |
| `ingestItem`, `updateRights`, `deleteItem` | For every item that is new, changed or gone |

## 2. Frame and adapter

The library `libs/go-connector` has what all workers do: the timetable, the comparison with K09, the reactions to every failure, health and measurements. An adapter knows one standard and only answers three questions:

| Question | Answer |
|---|---|
| What has changed since this token? | The items one after the other, each with whether it is gone and whether its sharing has changed, and then a new token. Without a token every item there is |
| Who may read this item? | Groups and people by their IDs at the IDM; only for sources with the rights mode `taken_over` |
| What is in this item? | Its content |

What an adapter has to keep:

- The ID of an item stays the same as long as the item exists, and its version changes with everything that K09 keeps of it: content, title, link, container and label.
- An adapter that cannot see its source says so. An answer without items means that the source is empty, and then K09 deletes what it has.
- An item that the worker may no longer read counts as gone, because whoever took this right away wanted that.
- A token promises that changes of sharing are found with it as well. A source with rights of its own that does not report them gets no token from its adapter, so every sync goes through all of it.

### 2.1 Files in a directory

`k09-connector-files`, standard `files` ([ADR-0044](../../decisions/ADR-0044.md)). The operator gives the container a directory; the worker reads it and nothing else.

| Of an item | Where it comes from |
|---|---|
| ID | The path below the directory. A file that is moved is a new one |
| Version | Its size and the times at which its content and its directory entry changed last |
| Container | The directory at the top in which it is; the mapping gives it its readers. A file at the top is in none, so only the entry `*` of a mapping covers it |
| Title, format | The name of the file and its ending. With an unknown ending K09 keeps the file, but nobody finds it by its content |
| Author | Unknown. Its passages count as external, unless the administrator says that the source is `curated` (part 1, 9) |

- No token: every sync goes through all names and reads the files whose version is another one.
- A directory without any file counts as a share that is not connected (ADR-0044), also when it loses its files while a sync runs.
- A link is not there, neither for a file nor for a directory, also when it takes the place of one after the worker has seen it. Otherwise somebody who may write where many read could show them a file from where few read.
- Names that begin with a dot, and the locks of Office (`~$`), are not there either.
- A file that changes while the worker reads it is left out until the next sync. Half a file never reaches K09.

## 3. Syncs

| Kind | What it does | When |
|---|---|---|
| `full` | Goes through the whole source. It delivers what K09 does not have or has in another version, reads the rights of the others again, and deletes what is gone | The first time; every 7 days; when an administrator has changed the source since the last one; when the source does not know the token any more |
| `delta` | Goes through what has changed since the last sync, and tries again what went wrong before (4) | Every 15 minutes, or at the interval that the deployment names |
| `rights` | Reads the rights of everything that K09 has | When somebody asks for it (`startSync`) |

`startSync` begins a sync of any kind at once. While one runs, it answers `k09.conflict.source_state`.

A source without tokens, e.g. a directory, only has full syncs, at the interval of the delta syncs.

**A long sync** of the whole source can take hours. Whenever the interval of the delta syncs is over, it looks at the changes in between, as a delta sync does, and stores the state. Without that K09 would hear late that something was shared or taken away, and confidential items would drop out, because their rights last an hour (part 1, 3.2). What such a look has shown is newer than what the listing of everything says about the same item later, so the listing passes it over.

**Order for one item.** What belongs to one item happens one after the other; several items are worked on at the same time (4, configurable). When the source reports that others may read an item now:

1. `updateRights` with `stale: true`, at once. From this moment nobody gets the item from the index without a live check (part 1, 3.2).
2. The worker reads the rights and calls `updateRights` again. The answer names the version of the content that K09 has.
3. Only if the source has another version, the worker reads the content and delivers it.

**The state** is stored after a sync, when every item of it is delivered, deleted or left out: the new token, when the last full sync began, and until when K09 has every change (`complete_until`), which is the time at which the sync began. A sync that ends early stores nothing. The next one begins at the same token; what K09 has already is delivered again and changes nothing.

**Memory.** During a full sync the worker holds the IDs and versions of all items that K09 has, about 200 MB for a million. It also remembers which items it has left out, and holds the content of the items that it works on.

## 4. What can go wrong

| What happens | Reaction |
|---|---|
| Nobody has set up a source for the worker, or one with another standard | The log and the health of the unit say so; the worker asks again every minute |
| The source is stopped | A sync that runs ends without a new state; the worker asks again every minute |
| K09 is away, halted or has too much work | The same request again, with the same `Idempotency-Key`, after 5 seconds and then after twice the time before, at most every minute, as long as it takes. No item is passed over |
| K09 refuses an item: too large, erased here before, an ID above 512 characters | The item is **left out**: `left_out` counts it, and the log has the error code and the hash of its ID. K09 keeps the revision that it has. The same version is not offered again before an administrator has changed the source or 7 days are over |
| K09 refuses an item for a label without a class, or for a class that is never kept | The same, and what K09 has of the item is deleted: nobody knows how to protect it now, or it may not be there |
| K09 fails at one item (`internal.*`), or the content of an item cannot be read | The item is left out. Every delta sync tries up to 1,000 such items again, a full sync all of them |
| The rights of an item cannot be read, or name more than 5,000 groups or people | The rights are reported as `stale`, so nobody gets the item from the index, and it is left out and tried again as above |
| K09 fails at a report about rights or at a deletion | The sync ends without a new state. A state that says K09 has every change would confirm rights that are gone |
| The source is away, or refuses the worker | The sync ends without a new state. The next attempt comes after a minute, then after twice the time before, at most at the interval of the delta syncs. Meanwhile the rights age, and the content drops out by itself (part 1, 3.2) |
| The source asks for fewer requests | The worker waits as long as the source says, and its health says `throttled` |
| The worker ends during a sync | The next one begins with the last state |

A worker never invents rights, a class or a content, and never reports a sync as complete that was not.

## 5. Health, measurements, proof

- `GET /v1/health` says `ready` after a sync that worked and for a source that is stopped, `syncing` until the first full sync has come to its end, `throttled` while the source wants to be left alone, and `degraded` when the last sync ended early or K09 takes nothing at the moment. `lag_seconds` is the time since the beginning of the last sync that came to its end; it is missing before the first one.
- Measurements: `mycelvion.k09.items` counts items by `outcome` (`delivered`, `confirmed`, `deleted`, `left_out`); `mycelvion.k09.sync.lag` is the lag.
- Every sync is a run of its own, so that all its calls and log lines belong together. The worker writes no evidence: K09 proves what takes effect (`w.ingest`, `w.rights`, `w.deletion`).

## 6. Security

- Only K09 may call a worker, also for its health. The one exception is a notification of the source, which proves itself with the secret of its subscription and only says that something has changed.
- The certificate of a worker opens `k09.ingest.v1` for one source and nothing else, and it reaches the outside only at its source.
- The log has neither names nor content of items, only hashes.
- Whoever connects to a source over the network trusts only the authority that the configuration names. TLS 1.3 with X25519MLKEM768; a source that cannot do that is an exception in the register (ADR-0018).

## 7. Tests

Every worker passes the same tests, with a stand-in for K09 that keeps the contract, and with a simulation of its source: what is new, changed, moved and gone; a restart in the middle; K09 away, halted, busy; items that K09 refuses; a source that is away, refuses the worker, or forgets the token; rights that change or cannot be read.

## 8. Deviations

| Design | Code | Why |
|---|---|---|
| Adapters (2) | Only the one for files | Microsoft Graph comes next, then the other standards of ADR-0003 |
| Items left out (4) | After a restart the worker knows only how many there are. It tries them again with the next full sync, within 7 days | K09 keeps their number, not their names |
| Change notifications (`receiveNotification`) | `k09.unavailable.not_built`; changes are found by delta syncs | A source outside would have to reach into the installation, which needs an entry of its own |
