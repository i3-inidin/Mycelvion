# K13 Evidence chain: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k13-evidence.openapi.yaml`](../../../contracts/k13-evidence.openapi.yaml) with [`k13-evidence.schemas.yaml`](../../../contracts/k13-evidence.schemas.yaml), [`k13-checkpoints.openapi.yaml`](../../../contracts/k13-checkpoints.openapi.yaml), [`k13-configuration.schema.yaml`](../../../contracts/k13-configuration.schema.yaml), [`k13-audit-package.schema.yaml`](../../../contracts/k13-audit-package.schema.yaml), [`k13-errors.yaml`](../../../contracts/k13-errors.yaml), [`evidence.proto`](../../../contracts/proto/mycelvion/k13/v1/evidence.proto), [`k13-events.asyncapi.yaml`](../../../contracts/k13-events.asyncapi.yaml), [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) and [`k13-event-types.operations.yaml`](../../../contracts/k13-event-types.operations.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  C[Components] -- gRPC/REST, mTLS --> A[Acceptor<br/>Go, ≥ 2 instances]
  A -->|validate schema, encrypt personal parts| L[Log<br/>Tessera]
  L --> T[(Tiles and entries<br/>object storage or volume)]
  L --> I[(Index<br/>PostgreSQL)]
  KP[Checkpoint service] --> L
  KP -->|sign| K18[K18 key service]
  KP -->|RFC 3161| TSA[Qualified time-stamping service]
  P[Audit package service] --> L
  P --> I
  V[Verifier<br/>open, command line] -. reads tiles and packages .-> T
```

| Building block | Task | Technology |
|---|---|---|
| Acceptor | Check context and schema, encrypt personal parts, hand over to the log, return the sequence number | Go; gRPC and REST |
| Log | Ordering, Merkle tree, tiles, durable writes | Tessera (Apache-2.0) |
| Index | Search by run, type, time, area, pseudonym | PostgreSQL (CloudNativePG); can be rebuilt from the log at any time |
| Checkpoint service | Sign checkpoints, fetch and store time stamps, add them later | Go |
| Audit package service | Build packages for a period or a case | Go |
| Verifier | Independent verification of packages and log | Go, published as a separate program |

**Language (ADR-0001):** Go, because Tessera and the tools for C2SP formats are available in Go. The hot path (acceptor) needs nothing that Go makes hard.

### 1.1 Units and their names

| Unit | Name in its certificate | Answers |
|---|---|---|
| `k13-acceptor` | `k13` | `k13.evidence.v1`: writing, reading, proofs, the tree head, health |
| `k13-checkpoint` | `k13-checkpoint` | `k13.checkpoints.v1`: the checkpoints, whether they are signed |
| `k13-package` | `k13-package` | The audit packages (`/v1/audit-packages` of `k13.evidence.v1`) |
| `k13-verifier` | none | Nothing; it runs outside the installation (5.3) |

The unit that answers the main contract carries the component's number as its name, so that every writer checks for one name only (K22 LLD 3). The other units call the acceptor like any other component. The acceptor calls only `k13-checkpoint`, for the last checkpoint after a start (4.1). Each has its own store: `k13-checkpoint` keeps the checkpoints it has signed apart from the log and its index, because whoever can change the log must not be able to change what the next tree is compared with.

---

## 2. Entry

### 2.1 Structure

```json
{
  "type": "f.retrieval.evidence",
  "version": 1,
  "time": "2026-12-14T16:01:02.345Z",
  "source": "spiffe://customer-a/k09",
  "area": "sales",
  "run": "0193c1a2-…",
  "purpose": "answer",
  "principal": "p-7f3a…",
  "actor": "a-assistant",
  "fields": { "evidence": "k09:doc/4711@3", "decision": "allowed", "rule": "k03:r-12@5" },
  "personal_parts": [
    { "ring": "k13.person/p-7f3a…/2026/standard", "key": "k13.person/p-7f3a…-2026-standard@1", "ciphertext": "…", "wrapped_key": "…" }
  ],
  "previous": "sha256:…"
}
```

| Field | Meaning |
|---|---|
| `type`, `version` | Event type from the `k13.event-types.v1` catalogue; determines the allowed `fields` |
| `time` | Time of acceptance by K13 (not the caller's; the caller's time may appear as a field) |
| `source` | Component from the mTLS certificate (issued by K22), never from the request. Writers need no K02 token (I-23); when a person or agent is behind the entry, their pseudonyms come from the forwarded token. Without a token only K02 and K14 may name a principal in the entry: K02 issues the tokens, and K14 works while K02 does not |
| `run`, `purpose` | From the mandatory context |
| `area` | From the forwarded token; an entry without a token has none (L13-5) |
| `principal`, `actor` | Pseudonyms from K02 (`sub`, `act`); never real names |
| `fields` | Only the fields allowed for the type: references, hashes, results, rule and version information |
| `personal_parts` | Encrypted data with a personal reference, separate per person concerned (2.3) |
| `previous` | Leaf of the previous entry; allows simple verification in a stream in addition to the Merkle tree. The first entry of an epoch has the hash of the empty tree (SHA-256 of nothing) |

The leaf in the Merkle tree is the hash over the canonical form of the entry (JSON per RFC 8785), as RFC 9162, 2.1.1, defines it: SHA-256 over a zero byte and that form. Encrypted personal parts are included; after a key is destroyed, the hash stays the same. Sequence number, epoch and leaf are not part of the form: they follow from the entry's place and content. The canonical form has at most 65,535 bytes, the limit of a log entry in C2SP `tlog-tiles`.

### 2.2 Event types

The catalogue `contracts/k13-event-types.yaml` (with platform operation types in `contracts/k13-event-types.operations.yaml`, and the versions that only earlier releases wrote in `contracts/k13-event-types.released.yaml`) defines for each type the allowed fields, their types and whether they are personal. Rules:

- Fields not listed in the catalogue lead to rejection (`k13.invalid.field`).
- Free text is allowed only in fields marked `personal` or explicitly `free_text_allowed`; the default is no.
- New types come with the LLD of the writing component and raise the catalogue's minor version.
- **Versions.** Every change of the fields, their values, the writers, the retention class or the meaning of a type raises the number of the type, once per release. So a type and its number mean the same for good, also for somebody who checks the entry after ten years. Before the first release the numbers may still move. **A field type never changes** either (`code`, `ref`, or `Id` in `common.yaml`), because it would change every version that has it: a new meaning gets a new name.
- **Accepted in one release, written from the next one on.** The catalogue names for a type the version that this release writes and, if there is one, the next version, which nobody writes yet. K13 takes what the release before wrote, what its own release writes, and what the next one will write. It checks an entry against the version that the entry names. A new type is a next version without a current one, and a type that ends is taken for one more release. **A type whose entries somebody reads does not end:** it stays in the catalogue although nobody writes it any more, because a reader stops at a type that it does not know. When nobody reads it any more, one release takes `exact` away with a new version, and a later one takes the type out. So components and K13 can be updated and rolled back one by one and in any order, and no entry is refused because of it (I-03). It also means that a writer that was taken out of a type can go on writing the old version for one more release, also when a security fix has taken it out.
- **In the catalogue** the next version stands under `next`, complete and not as a difference. With the release that writes it, it takes the place of the current one. `tools/contracts/released.py` then puts the old one into the file of the released versions, together with the last release that wrote it, and nobody edits that file. K13 takes from there what the release before wrote; the verifier knows all of it. A next version that a release has published keeps its form; a changed one gets a new number, because the verifier of that release has the old form for good.
- **CI compares** the catalogue with that of the last release, which is the newest tag `v<major>.<minor>.<patch>`. The tag has to be in the history of the branch that the change goes to; otherwise a change could bring its own release and would be compared with itself. CI fails when one of the two K13 would refuse the entries of the other, when a number or a field type has got another meaning, or when an exact type has lost a writer or is gone, because readers would then stop at its earlier entries. It also fails when the file of the released versions does not name that release, or has lost or changed anything that it had in the last release or in the base of the change. **So after a release CI fails on purpose** until somebody runs `tools/contracts/released.py --release` and the change with it is merged: from then on every change is compared with that release.
- **The exception** is for what cannot wait for a release, such as a security fix: K13 accepts the new version and the component writes it in the same release. The type says `k13_first: true` in that release. An exact type cannot have it, because its readers in the older release would stop for good at the new entries after the whole release went back: such a change takes two releases, one that only accepts and one that writes. With the exception K13 is updated first, and it is never rolled back alone ([K18 LLD part 4, 6.1](../K18-keys-package-operations/lld-operations.md)).
- **An entry that waits** in a component keeps the version with which it was made, and is sent and repeated with it. Its content is of that version, and K13 knows a repeat only when it says the same.
- `writers` names components, and a component stands for all of its units except the outward ones (interface catalogue 6). **An exact type** (`exact: true`) names units instead, by the name in their certificate, and nobody else may write it. A type is exact when somebody acts upon its entries: a component that repeats after a restore what it has proven (5.1), or one that takes an entry as an order. Otherwise a connector of K09, which talks to a system outside of the platform, could prove a deletion, and K09 would carry it out at its next start. Two units stand in such a type only when they share one database, such as `k09` and `k09-ingest` in `w.deletion`. `k02.person` is not exact: three units of K02 write it, and nobody acts upon these changes.
- Prefixes: `f.` question, `w.` knowledge, `h.` action, `t.` task plan (ADR-0020), `l.` learning, `k02.` to `k22.` component-specific, `system.` operations.
- Field types are identifiers, numbers, times, hashes and references in ASCII without spaces (`k13-event-types.yaml` defines each). A name or an address does not fit any of them.

Initial types (from HLD 3.1 to 3.4 and the K18 LLD):

| Type | Writer | Main fields |
|---|---|---|
| `f.question` | K05 | Channel, question hash, data class |
| `f.access` | K03 | Decision, rule and version, reason code |
| `f.retrieval.evidence` | K09 | Evidence reference with version, decision, live or index |
| `f.model` | K10 | Model, provider, data class, routing rule, result and reason, models left out, tokens, costs; two entries per provider: `sent` before it gets the call, and the end, which refers to the first; or one with result `refused` when nothing left K10 (K10 LLD 3.6) |
| `f.answer` | K05 | Entry of the question, which has exactly one end; answer hash, evidence references, outcome with the reason, task and question class, status, abstention yes/no, memory entries used (references only) |
| `k05.conversation` | K05 | Conversation that was destroyed, or claims taken out of it because an original was deleted (I-09); reason, never content |
| `w.ingest`, `w.rights`, `w.derivative`, `w.deletion` | K09 | Source, original reference, version, version of the rights with a hash of the readers, kind of derivative |
| `h.declaration`, `h.decision`, `h.approval`, `h.execution`, `h.reconciliation` | K11 | Stage 2; fields with the K11 LLD and `k13.event-types.v1` |
| `h.token.issued`, `h.token.consumed`, `h.token.revoked` | K19 | Stage 2; fields with the K19 LLD and `k13.event-types.v1` |
| `h.guardian` | K20 | Stage 2; blocks only, fields with the K20 LLD |
| `t.plan` | K02 | Plan, grant, mandate kind, change (signed, refused, closed, failed, expired), plan hash, decisions per step |
| `t.step` | K01, K05, K09, K10, K11 | Plan, step, attempt, token `jti`, result (done, failed, unresolved, refused, blocked, unknown), reason, `idempotent` flag, actual duration; the entry a retry cites by sequence and hash (ADR-0034, ADR-0038) |
| `k02.task-grant`, `k02.standing-order`, `k02.order-key`, `k02.user-assertion` | K02 | Mandate and grant; order signed, fired, refused or ended, with content hash; key enrolled or revoked; assertion released or refused for a plan step |
| `l.recorded`, `l.feedback` | K12 | Run, tool version, outcome code, feedback (class only) |
| `l.deletion` | K12 | What learning no longer holds: cause (original deleted, statement invalidated, erasure, retention, person left), object or request, number of run records, whether the personal store went |
| `k18.journal.section`, `k18.journal.loss` | K18 | Chain, first and last entry with its hash; what a restored database of K18 has lost of a chain (K18 LLD 4.6) |
| `k18.key.destroyed`, `k18.key.locked`, `k18.update`, `k18.restore`, `k18.remote-access` | K18 | Fields in `k13.event-types.v1`. The entries about keys have hashes instead of references, because the name of a ring has a pseudonym |
| `k18.feature` | K18 | Operator feature switch: feature, areas, change (added, prepared, refused, second person waiting, activated, deactivated), state version, hashes of the warning shown and of the reason, jurisdictions considered; the acting person as a personal part (ADR-0028) |
| `k18.secret` | K18 | Secret owner, name, version, change (created, rotated, read, refused, overlap ended, destroyed), reading workload; never the value (ADR-0038) |
| `k14.halt`, `k14.release`, `k14.journal.gap` | K14 | Halt, change and its time, scope, target, effect, reason code, what allowed it, second person; the gap stands before entries that K14 had to forward late |
| `k17.access-request`, `k17.erasure` | K17 | Request, scope, destruction certificates |
| `k17.loss` | K17 | Request or legal hold that its database lacks after a restore and that counts as dealt with by the configuration (K17 LLD 3.6) |
| `k22.certificate`, `k22.trust-bundle` | K22 | Certificate issued, renewed, refused, revoked or expired; bundle version and manifest hash |
| `system.timestamp.gap` | K13 | Period without time stamp and reason; one entry when the gap has begun, still without its end, and one when it has ended (4.2) |
| `system.checkpoint_key` | K13 | After a halt of the key for checkpoints: the last checkpoint by the locked key, the locked and the new keys, and the entry in the journal of K18 that proves who signed it (4.1) |
| `system.refused` | all | A call that ended without its result, if no other entry says why: operation, code, caller, origin (interface catalogue 5) |

### 2.3 Personal parts and erasure

- For every person concerned, every calendar year and every retention class there is a ring `k13.person/<pseudonym>/<year>/<class>` in K18. K13 creates it on first need. A person has at most one ring per year for each class in use, so at most three per year.
- An entry has one personal part for each person concerned, which holds all fields about them. K18 makes a data key for every part and wraps it under the person's ring. K13 encrypts the part with AES-256-GCM and stores the wrapped data key next to the ciphertext. The additional data are type and predecessor of the entry, so a part opens only in its own place. The predecessor is named by its leaf (`previous`) and not by its number, because numbers begin again with every epoch (6.1). The exact form is in the contract (`PersonalPart`).
- K13 gets the data keys before the entry has its place and encrypts when it has one. So nobody else waits for K18, and the year of the ring is the year in which the entry is stored.
- **Data subject access** (GDPR Art. 15): only via K17. K13 searches the index by pseudonym, unwraps and hands the parts to K17.
- **Erasure** (Art. 17): K17 has the person's rings destroyed via K18. The index removes the pseudonym. The entries remain, the personal parts are unreadable, and all proofs stay valid.
- **Retention:** each event type belongs to a retention class in the catalogue (`retention_classes`: `short` 1 year, `standard` 3 years, `long` 10 years, each from the end of the calendar year; default `standard`). An installation assigns types to classes and sets the periods. A personal part is encrypted under the ring of its type's class, so one destruction ends exactly the parts whose period is over. When a class's period for a year ends, K13 has K18 destroy that year's rings of that class for all persons, except rings of persons under an active K17 legal hold (K17 LLD 3.1), which are retried when the hold is released. Non-personal fields stay permanently.
- Because personal parts are also only encrypted in backups, erasure applies to backups from the `backup_free_from` time of the destruction certificate (K18 LLD, 4.8).

---

## 3. Writing

### 3.1 Flow

```mermaid
sequenceDiagram
  participant C as Component
  participant A as K13 acceptor
  participant K18 as K18
  participant I as Index (PostgreSQL)
  participant L as Log (Tessera)
  C->>A: write(entry) with mandatory context
  A->>A: Check context, type, version, field list
  A->>K18: wrap (only if there are personal parts)
  A->>I: Record the round with its content
  A->>L: Append the round
  L-->>A: Durable and part of the tree
  A-->>C: Sequence number, leaf hash
```

- Confirmation comes only once the sequence number is durably assigned. From then on, the component may take effect outside (I-03).
- **Rounds:** `previous` needs one writer that gives out the places one after the other. It takes all submissions that wait, until it has 500 entries, records them in the index together with their content in one transaction, and then appends them to the log. So the cost of a durable write is shared by all who wait. The content stays in the index until the next round, when the log is known to have it. Before anything of a round is confirmed, K13 proves to itself that the new tree contains the one before (consistency proof), so the log cannot be replaced under a running K13.
- **After a failure** nobody knows how far a round came. K13 takes and confirms nothing until index and log agree again. A round that reached only the index is finished with the content recorded there; an index that lacks entries is filled from the log. The caller of such a round got no confirmation; it learns the place of its entry by writing it again with the same key. Any other difference is a contradiction and halts with `k13.halted.consistency` (section 7).
- **Batching:** components may batch up to 500 entries or 50 ms (`POST /v1/entries:batch`). They are taken together or not at all, and each entry gets its own sequence number.
- **Duplicate submission:** every entry carries a caller key (`Idempotency-Key`). Same key and same content give the same sequence number; same key and different content are rejected. The content is type, version, source, area, run, purpose, principal, actor, fields and what the entry says about people, so a repeat belongs to the run of the first time. What an entry says about people can be compared only after K18 has opened it, so such a repeat needs K18 as the first time did. The keys are only in the index, not in the entry; an index that had to be rebuilt from the log knows the entries but no longer their keys.
- **Repeats after a restore with a loss** (6.1): the keys of all entries that are left still hold, and a repeat gets the place in the epoch before. The key of a lost entry is free again, so the entry gets a new place. What the index has about lost entries, their rows and the content of the last round, stays there, because it is the only trace of them.
- Target: 95th percentile ≤ 50 ms for single entries, 2,000 entries per second per installation in the `standard` profile (to be measured). Whoever raises it also raises how many proofs of possession an instance remembers (K02 LLD 4.3). Single entries are measured so far only on a CI runner, which is not the reference hardware of ADR-0032, E0-9 ([tools/stand](../../../tools/stand/README.md#speed)).

### 3.2 Halt on failure

- Every component that takes effect outside calls `write` before the effect and waits for the confirmation. If none arrives (timeout 2 s), the component answers `halted`.
- K13 sends K14 a heartbeat with the acceptor's state every 5 seconds. If it is missing for 30 seconds or K13 reports `halted`, K14 halts the crossings.
- **Each unit speaks for itself:** the acceptor says whether entries are taken, `k13-checkpoint` whether the tree still contains what was signed. Both report a halt at once and say it again every 5 seconds while it is true, the acceptor with its heartbeat, `k13-checkpoint` with `k13.halted`. A heartbeat of the one says nothing about the other; the source of an event names the unit.
- **When K14 hears of a halt:** at once when index and log contradict each other and when a new epoch waits for two people (6.1), and after 5 seconds when index or log cannot be written. Whoever needs an entry in these seconds gets no confirmation and halts by itself, while the word to K14 stops the whole installation and is followed by an observation phase. Until then K13 sends nothing, and never `ready`. A heartbeat that could not be sent is not sent later. K14 can also ask `health`; the answer is never delayed or softened. While a new epoch waits, it is `halted` with a log that is `ready`: entries are taken, but not from everybody.
- K13 never writes to a buffer to fill in later. What is not in the log did not happen (Keyportis pattern).

### 3.3 The patrol

Only what is read is compared with the tree (5.1). An entry that nobody reads could be changed for years, until no backup with the right one is left. So the acceptor reads the logs of all epochs (6.1) again and again, beside writer and readers: every entry against its leaf, every hash of the tree through the proofs of the entries, and every row of the index against its entry. Only the idempotency keys cannot be compared, because the log does not have them.

- **Pace:** 256 entries, which is one file of the log, then 100 ms rest. That makes about 2,500 entries a second at most. A new round begins an hour after the last one began, or at once when the last one took longer. The first one begins when the unit starts.
- **A contradiction** halts at once, as if a reader had found it (7). The acceptor looks at the same place again every second and goes on when it is right. It also notes the place in its database. So a restart does not end the halt: the next process looks there before it takes its first entry.
- **An entry that cannot be read** proves nothing, so entries are still taken. The patrol stays at that place, and the readiness report of the unit names it as a notice until it can be read.
- **A wrong row of the index:** the log is the truth, and it can fill the index again. The administrator keeps a copy of the database and deletes this row and all behind it; K13 writes them anew. Their idempotency keys are lost (3.1).

---

## 4. Checkpoints and time stamps

### 4.1 Checkpoint

- Format per C2SP `tlog-checkpoint` (signed note): origin `mycelvion/<installation>` in epoch 1 and `mycelvion/<installation>/epoch-<n>` from epoch 2 (6.1), size, root hash, signatures.
- Every minute (or after 10,000 entries), the checkpoint service signs via K18 with `k13.checkpoint`: Ed25519 **and** ML-DSA-65, both as lines of the signed note (K18 LLD 4.11). A checkpoint with only one signature is invalid.
- Both signatures are over the text of the note and carry the origin as the name of the signer. Each line names its key by the first four bytes of a SHA-256 over origin, line feed, type and public key (C2SP `signed-note`). The type of Ed25519 is `0x01`. C2SP has none for ML-DSA-65, so ours is `0xff` followed by `github.com/i3-inidin/Mycelvion/ml-dsa-65`, as C2SP recommends for types without a number of their own. A tool that knows only Ed25519 can still check the first line. The text has exactly three lines and one form; a note that writes the same in another way is invalid ([`libs/go-checkpoint`](../../../libs/go-checkpoint/README.md)).
- Before signing, the service checks the consistency proof to the previous checkpoint. If it fails, nothing is signed; K13 halts and reports to K14 and K21.
- **Every 5 seconds** the service asks the acceptor for the tree and compares it with its last checkpoint: the same epoch, not fewer entries, with the same number the same root. The next epoch is taken as 6.1 says. A tree that has grown is signed when the last checkpoint is a minute old or 10,000 entries are new; a tree that has not grown is not signed again.
- **The previous checkpoint counts only with its signatures.** The service opens its note with the keys that K18 publishes before it proves anything with it. So nobody can replace log and register together without the keys. The service also keeps the last checkpoint in memory; a register that has lost it gets it back.
- **A key that was replaced meanwhile.** The service remembers the keys that K18 publishes for some minutes. If K18 names another key for the signature, refuses the one that was chosen, or the previous checkpoint has a newer one, the service reads the keys again and begins the whole comparison anew, once. It does not just sign again: after an emergency rotation the previous checkpoint counts only under a condition, and a new key must not confirm what follows from it before.
- **After a halt of the key `k13.checkpoint`** K18 publishes the key no more and signs with a new one (K18 LLD 4.7). The last checkpoint is then by a locked key, which somebody else may have as well. How old it is proves nothing, because a key can be stolen long before anybody locks it. So both units open it with the locked keys and treat it in two ways:
  - **It can accuse.** The tree has to contain it, like every other one. Otherwise K13 halts with `consistency`, whoever has signed it: an entry that somebody may hold a checkpoint about must not disappear without a word.
  - **It cannot acquit.** K13 goes on from it only when K18 confirms that it has made both signatures (`confirmSignatures`). Otherwise whoever has the stolen key could put a checkpoint about a log of their own in the place of the last one, and the new key would sign what follows from it.
  - When K18 confirms it, `k13-checkpoint` signs the next tree with the new key. In the same transaction as that checkpoint it writes the entry `system.checkpoint_key`: the last checkpoint by the locked key, which keys were locked and when, the new ones, and the place in the journal of K18. While K18 is still locking the key it waits. Nobody has to do anything, and no epoch begins.
  - When K18 has no record of it, or when K18 neither publishes the key nor has it among the locked ones, **nobody knows whether the checkpoint is genuine**. K13 then halts with the reason `checkpoint_key` and does not say that anything was forged: after a restore K18 may have lost the record or the key. It goes on by itself when K18 confirms. When K18 does not answer, nothing is concluded: the next checkpoint comes later, and an acceptor that starts waits.
  - **A new epoch** asks K18 as well, but it begins also without a record, because two people confirm it, and they read of it (6.1, steps 5 and 6).
  - **Limits.** What K18 confirms is as good as its database (K18 LLD 4.7). Everybody else knows only the published keys: from the lock to the next checkpoint, about a minute, K15 and K17 cannot open the last one and say so. For about a minute after the lock `k13-checkpoint` can still remember the locked key among the published ones, beside its successor; if it signs in that time, the last checkpoint counts like every other one, K18 is not asked, and the evidence chain gets no `system.checkpoint_key` (K18 LLD 4.7 and part 4, 6.2, name the same minute).
- **After every start** the acceptor asks for the last checkpoint before it takes its first entry. It opens the note with the keys that K18 publishes, or as said above with a locked one, and compares: the same epoch, not fewer entries, and with the number of the checkpoint the same root. Otherwise entries would get the places of lost ones, and that would contradict checkpoints that others hold (6.1). Once is enough, because every later tree has to prove that it contains the one before (3.1). Without an answer from `k13-checkpoint` or K18 the acceptor takes nothing and asks again every second. If nothing was signed yet, there is nothing to compare. This makes no circle: `k13-checkpoint` is ready with its own store, and K18 publishes keys without K13 (K18 LLD 4.6).
- **Checkpoints from outside:** the configuration can have the last checkpoint that somebody has kept outside of the installation, and the last one with a time stamp (`known_checkpoints`). They are for the start after a restore (6.1). The service checks their signatures, adds them to its register and proves that the tree contains them; otherwise it halts. One by a locked key counts here without a question to K18, because it can only accuse. One by a key that K18 does not know does not count, and nothing is signed until it is taken out of the configuration or K18 knows the key. Before they are in the register it does not answer which checkpoint was the last one, so the acceptor takes nothing.
- **Contradiction or no answer in the signing service:** a proven contradiction halts, and stands until a comparison shows that it is over. When the acceptor, K18 or the register do not answer, nothing is signed and nothing is halted: entries are still taken and proved, only the next checkpoint comes later. K15 and the administrator see that (`signing: delayed`).
- **Without any checkpoint** the first tree is taken as it is. From inside nobody can tell a new installation from one whose register was lost; that shows only from outside, by time stamps and the witness (4.2, 4.3). The service writes a warning to its log when such a tree has 10,000 entries or more.
- K18's journal sections are taken in as entries of type `k18.journal.section`. Checkpoint signatures appear there and therefore in the next checkpoint (no loop, K18 LLD 4.6).

### 4.2 Time stamps under eIDAS (ADR-0006)

- Every 15 minutes (configurable from 5 to 60 minutes) and on demand for audit packages, the service fetches a **qualified time stamp** per RFC 3161 for the latest checkpoint. The SHA-256 of the signed note is stamped; only hashes leave the platform.
- **When:** The last checkpoint gets a time stamp as soon as the last time stamp is an interval old, and at once in an epoch that has none. A checkpoint that has one does not get another. After a failure the service asks again every minute. Checkpoints never wait for any of this.
- The time stamp is verified (signature, provider certificate against the EU trusted list, hash) and written to the log as a `k13.timestamp` entry.
- **A time stamp counts only if all of this is true** ([`libs/go-checkpoint/timestamp`](../../../libs/go-checkpoint/README.md)):
  - The provider granted it, and it repeats the random number of our question. A stamp that was kept is checked without that number.
  - It states the hash of exactly this note, with SHA-256, SHA-384 or SHA-512, and nothing marked critical that we do not know.
  - It has one signature, by RSA from 2,048 bits, ECDSA or ML-DSA. The signature covers the hash of the statement and the hash of the signer's certificate (`signingCertificateV2`, RFC 5816; the older attribute with SHA-1 is not enough).
  - The certificate is for time stamps and for nothing else, and says so in a critical extension (RFC 3161, 2.3).
  - The certificate, or one it was certified by, is among those the reader trusts, and all were valid at the time of the stamp.
- The primary provider is a qualified time-stamping service on the EU trusted list, chosen per installation; the fallback is SK ID Solutions (Estonia). A Swiss provider qualifies only if its service is on the EU trusted list; ZertES recognition alone is not enough (decided 15 Dec 2026). The second provider is asked only when the first one gave no time stamp. Entry and checkpoint name the provider that gave it.
- **Configuration:** one JSON document per installation (contract `k13.configuration.v1`) names the one or two services, the certificates that count and the interval. `k13-checkpoint` does not start with a document that breaks the contract or with a certificate it cannot read. A document without services is allowed: nobody is asked then, and the evidence chain says so with a gap.
- **Offline or on failure:** checkpoints continue. As soon as the service is reachable, the latest checkpoint is stamped; a consistency proof links it to all unstamped ones. The time in between is evidenced only by our own signatures. K13 writes `system.timestamp.gap` for this, and every audit package states the gap.
- **A gap** begins when a checkpoint has waited two minutes longer than the interval. K13 writes an entry then, with the time at which that checkpoint was signed and the reason, but without an end. When a time stamp comes, a second entry has the same beginning and the end. The reason is `offline` when no provider is set, when none could be reached, or when the service itself did not run, and `provider_outage` when a provider answered without a valid time stamp. The entries wait in the database of the service while the acceptor takes none.
- **After a loss** (6.1) a time stamp over a tree that is gone still proves when its own checkpoint existed. It proves nothing about the checkpoints before it any more, because the consistency proof needs the entries that are lost. What came back is covered by the first time stamp of the new epoch, because the first entry there names the restored tree. If checkpoints of the old epoch still waited for a time stamp, the gap that began with them ends with this one. The entry `k13.timestamp` names the epoch of its checkpoint (version 2).
- **Post-quantum:** qualified time stamps are still signed classically by the providers. Their evidence therefore rests on the dual checkpoint signature underneath; as soon as qualified providers on the EU trusted list offer post-quantum time stamps, existing stamps are renewed with them (re-time-stamping, as in RFC 4998), and the provider setting prefers them (guideline 7.7, PQ-7). No old stamp has to be found for that: the entry of each one has the hash of its token, so the next time stamp covers the tokens of all earlier ones.

### 4.3 Witness (optional)

On the customer's request, a witness outside our administration countersigns every checkpoint (protocol per C2SP `tlog-witness`), for example a service run by the customer's internal audit. Then not even the operator can roll back the state unnoticed (Actarius pattern).

---

## 5. Reading and verifying

### 5.1 Access

| Reader | What | Check |
|---|---|---|
| Components | Their own entries of a run (e.g. K11 for "unresolved") | mTLS, purpose. Without a token a component sees only what its own units have written. The number in the names of the certificates decides, so `k09` and `k09-ingest` see each other's entries: they share their data, and after a restore one has to notice what the other has lost. A search must name the run, or one type and a start time (K09 finds the deletions that a restored database does not know, K09 LLD 3.4) |
| Internal audit, security | All entries of their areas without personal parts | K03, action `audit.read` on the area's `AuditScope` |
| K17 | When the chain of the installation began, for the years whose rings an erasure names (K17 LLD 3.4) | mTLS. The time of the first entry of the first epoch, and nothing else of it. Not found when a loss has left nothing of that epoch |
| Employee representatives | Summaries and entries without personal parts | K03, role from K17 |
| K17 | Personal parts for access requests and erasure, in an audit package | K03, request from K17 |
| The person, through K01 | Entries of runs where they are principal ("my agents' activity", K01 LLD 3), with their own personal parts only | Person's token, purpose `personal-memory`; no administrator role reads through this path |
| External verifiers | Checkpoints, proofs, tiles, audit packages | no rights needed for what holds only hashes; packages only with approval |

The tiles contain only hashes. The entries themselves are stored separately and readable only through the API.

**With the token of a person** K13 asks K03 before it reads anything: `audit.read` on the `AuditScope` of the area that the call names, or of the token's area when it names none. The answer has the entries of this area, whoever wrote them, and nothing else. It does not say that a run has entries of other areas or without an area (L13-5). A single entry of another area is not found. The decision is an entry of K03, so every such read leaves a trace. When K03 does not answer, nothing is read; writing goes on, because K13 needs K03 for nothing else (I-23). Reading what one's own agents did (purpose `personal-memory`) is not built yet.

K13 checks what it shows before it shows it: entries and proofs against the root of the tree it last saw, a hit of a search also against its row in the index. A changed row can therefore not show an entry to somebody who may not read it. Readers see only what is confirmed. They go on during a halt as long as the log can be read; a search also needs a complete index. A reader that meets a contradiction gets `k13.halted.consistency` and no content, and K13 takes nothing more until the same place is right again. A page of a search ends after 1,000 entries or about 8 MB, whichever comes first.

**Whoever acts upon its own entries checks who has written them.** K13 shows a component what all of its units have written, and it refuses a writer that the type does not name. The readers in `libs/go-trust` and `libs/rust-trust` look at the source again all the same: an entry of an exact type (2.2) by anybody else ends the reading with an error. K13 itself acts upon two types, without that reader, and does the same. A first entry of an epoch (`system.restore`) by anybody but `k13` is a contradiction, and K13 halts; both units look at that. A release (`k14.release`) by anybody but `k14` does not confirm an epoch; the log of the acceptor names the entry, and so does its readiness report as long as the epoch waits (6.1). Both compare the whole name, with the installation in it. A reader in another language has to do the same. K13 is one place, and a mistake there would become deletions, switches and policy sets everywhere.

**Whoever acts upon its own entries reads every version that the type ever had, and the next one**, because entries stay when the type changes, and because a unit of the next release can run beside it. So a component whose entries get a next version learns to read it in the same release in which the catalogue names it. A reader that finds a version it does not know acts upon nothing and says so, as with a wrong writer. That can only be an entry of a later release, after a rollback over more than one.

**An answer is about one epoch and names it.** When the caller names none, it is the one that takes entries now. Whoever needs what was written before a restore asks for each epoch, from the first one on (6.1). A confirmation has the sequence number and the leaf, but not the epoch; whoever looks for such an entry after a restore finds it by its leaf.

**Which epochs a component has to read.** After a loss, entries of an earlier epoch are still true, but numbers begin again, and an entry that is missing can be one that was lost. So a component reads **all epochs** when what an entry says holds by itself, and when it compares only its own identifiers or the order of its steps. It stays in the **current epoch** when it tells entries apart by their numbers, or when it concludes something from an entry that is not there.

| Component, entries | Epochs | Reason |
|---|---|---|
| K03, steps of policy sets (`k03.policy-set`) | all | Two people stand behind a version, whichever epoch says so. Without the earlier ones every area with rules of its own would halt (K03 LLD 5.4) |
| K05, questions without an end (`f.question`, `f.answer`) | only the current one | It ends a question that has no end in the chain with "nobody got an answer". The end can be lost, and then this would be untrue |
| K10, calls to models without an end (`f.model`) | only the current one | As for the questions of K05: it closes the call with "nobody knows how it ended" (K10 LLD 3.6) |
| K05, ended conversations (`k05.conversation`); K09, deletions (`w.deletion`); K17, requests of people and legal holds (`k17.request`, `k17.legal-hold`); K18, its journal, destroyed and locked keys, switches and secrets (`k18.journal.section`, `k18.journal.loss`, `k18.key.destroyed`, `k18.key.locked`, `k18.feature`, `k18.secret`); K19, tokens (`h.token.*`) | all, since the last one they know | What they have proven before a loss is still true: what was deleted, destroyed, refused or switched off stays so, also when their database is an older copy. They compare their own identifiers or the hash of an entry, never its number. K19 also keeps the number of the epoch itself (6.1, step 7) |
| K03, explanations of decisions (`f.access`) | the current one | The question names no epoch (K03 LLD 12, L03-16) |
| K15, entries behind the answers of a test run; K17, its entries about a request | the epoch of the last checkpoint | They look up an entry by its number and compare its hash, so they never take one for another. What stands in an earlier epoch K17 names as without proof. For K15 it is missing, and the question counts as not proven: a test run over a loss has to be repeated |

`k13-checkpoint` also reads single entries, but it names the epoch in every question. Go components read with `evidence.Reader` of `go-trust`: `Since` and `After` for all epochs, `Each` and `OfRun` for the current one. Rust components read with `evidence::Reader` of `rust-trust`: `since` for all epochs. Both show the version of each entry. They compare it with the highest version that the catalogue knows, the next one included. When an entry is newer than that, they give back nothing of the answer and name it, as with a wrong writer: nobody guesses what the newer release has meant. In an update after the exception (2.2) that happens as well, because the older release did not know the version before.

An entry that waits in a component until K13 takes it keeps the version with which it was made, and is sent and repeated with it. K02, K11, K16, K19, K21 and `k13-checkpoint` keep it with the entry.

### 5.2 Audit package (output 3)

An audit package is a signed archive with:

- the selected entries (by period, run or case), without personal parts unless the approval covers them;
- inclusion proofs for every entry;
- the checkpoints and consistency proofs over the period;
- the time stamps and the providers' certificate chains;
- the K18 verification keys for all versions involved;
- a list of time-stamp gaps;
- the epoch transitions in the period, each with its `system.restore` entry (6.1);
- instructions for the verifier.

**Form** (contract `k13.audit-package.v1`). The archive has the file `package.jsonl` with one JSON object per line. First the line that says what the package is about, with the keys; then each epoch in ascending order, its checkpoints by size and after them its entries by number; last a line with the number of lines, so that a package that was cut off is noticed. Entries and checkpoints have the form of `k13.evidence.v1` and `k13.checkpoints.v1`, so a package is a collection of answers that K13 gives anyway. Whoever reads it needs to remember only the line before and which checkpoints have a time stamp, however long it is.

Gaps of the time stamps and restores are not lists that somebody would have to believe. They are the entries `system.timestamp.gap` and `system.restore` with a proof like every other, and a package has those of its period whatever else was asked for.

An entry whose personal parts are left out is marked with `withheld`. Its leaf covers the encrypted parts too, so the package cannot prove what the rest of the entry says (L13-6).

Creating a package is itself an entry (`k13.audit-package`).

### 5.3 Verifier

A standalone program (Go, AGPL-3.0, published with Mycelvion). It verifies without access to the installation:

1. Checkpoint signatures with the verification keys in the package.
2. Consistency between all checkpoints.
3. Inclusion of every entry.
4. Time stamps against the EU trusted list.
5. The chain via `previous` within gap-free ranges.
6. Every epoch transition: the first entry of the new epoch is `system.restore`, its `last_witnessed_checkpoint` and `last_witnessed_root` match a witnessed or time-stamped checkpoint of the previous epoch, and its `restored_size` and `restored_root` match a checkpoint of that epoch. No later checkpoint of that epoch had its time stamp an hour or more before the entry (6.1). When the entry names more entries as lost than any checkpoint is about, the report says that only the installation knows of them. Proofs never span two epochs in any other way.
7. Field lists against the event type catalogue, each entry against the version that it names. The program knows every version that a release has ever written. One that it does not know makes the result *not completely checked* and never *not valid*. That also holds for what the program reads in an entry itself: a `system.restore` or a `system.timestamp.gap` in a version that it does not know is named as not checked, with its place.

It computes the leaf of every entry from what the entry says, with code of its own. It also checks that no entry is missing where none may be: in a package about the whole chain, and in one about a period.

**What the reader brings.** A package proves that it fits together. Three things have to come another way, because whoever forges a package would put their own into it: the keys of the installation, the certificates that count for time stamps, and, if somebody has one, a checkpoint from an earlier time that the package has to lead to. With the last one a second history is found that the installation has signed with its own keys.

**Result.** The report names every fault with its place, and next to it what was not checked and what no package of this kind can show. There are three results, for people as a sentence and for programs as a number: *valid* (0) only if every check was made; *not valid* (1); *not completely checked* (3) when nothing is wrong but the reader has not named keys or certificates, when personal parts are left out, or when an entry has a type the program does not know. A package that cannot be read gives none of the three (2).

The result is a verification report that the tool can sign itself.

---

## 6. Data storage and operations

| Part | Profile `small` | Profile `standard` |
|---|---|---|
| Tiles and entries | Tessera with file system on a persistent volume | Tessera with S3-compatible object storage (choice L13-1) |
| Index | PostgreSQL, one instance | PostgreSQL, highly available |
| Acceptor | 1 instance | ≥ 2 instances |
| Checkpoint service | 1 instance | 2 instances, one active (leader election) |

- Tessera's data is encrypted with `k13.data` from K18, in addition to the personal parts.
- **Backup:** per K18.O. A restore follows 6.1.
- **Growth:** about 1 KB per entry without personal parts. At 2 million entries a day, that is about 0.7 TB a year. Older tiles can move to cheaper storage.

### 6.1 Restore and epochs (ADR-0032)

A restore can lose entries that were already in a signed checkpoint, possibly a witnessed or time-stamped one. Such a tree cannot be continued: new entries at the lost sequence numbers would contradict checkpoints that others hold. K13 therefore never extends or rewrites the tree after a loss and starts a new **epoch** instead.

The installation keeps its name (`INSTALLATION` in the settings of every unit), also on other machines and at another site. The name is in the origin of every checkpoint and in the source of every entry. Under another name K13 takes no old checkpoint for its own and halts, and no component finds what it has written, so none repeats what was deleted.

1. After a restore, K13 compares the restored tree with the last checkpoint it can find outside the backup. If the restored tree contains that checkpoint, nothing was lost and the tree continues. It can come from two places:
   - **The register of `k13-checkpoint`.** The acceptor compares the log with it by itself at every start (4.1). It is outside the backup of the log as long as both are not restored together.
   - **Somebody outside of the installation**, for the case that everything came back from the same backup. Two answers of `k13.checkpoints.v1` are worth keeping there: the last checkpoint and the last one with a time stamp. Everybody may read them without a certificate, for example internal audit or the backup of another site. How often they are fetched decides which losses can be shown. After the restore the administrator puts them into the configuration before K13 starts (`known_checkpoints`, 4.1). A cosignature of a witness (4.3) comes the same way.

   Without either of them nobody can see a loss from inside: the restored installation fits together. The journal of K18 does not help: it can say whether K18 has signed a checkpoint that somebody shows (4.1), but not which ones there were, and it comes back from the same backup.
2. Otherwise K13 halts and accepts no entries (4.1), and with the system halt `evidence_missing` so does the platform (K14 LLD 3.5).
3. **The administrator permits a new epoch** in the settings of `k13-acceptor`: its number, the reason, and until when, at most 24 hours ahead. It is a permission and no order. K13 begins an epoch only when entries are lost, when the number is the next one, and when what came back is what was written: the last checkpoint about as many entries and the index have to say so. Otherwise the readiness report says why not. One permission is for one epoch.
4. **K13 starts a new tree** with origin `mycelvion/<installation>/epoch-<n>`. Its first entry is `system.restore` (version 3): epoch, lost sequence range, size and root of the last witnessed (or time-stamped) checkpoint of the previous epoch, size and root of the restored state, and reason. The lost range ends with the last entry that a checkpoint covered or that the index still knows. Others after it may be lost as well; nobody can know.
5. **`k13-checkpoint` signs the change.** It believes the first entry only if that says no less than its own register: how many entries were signed, and which checkpoint is the last one with a time stamp. It may say more, because the index can know of entries that were never signed, and because the register can be older than the checkpoints that were kept outside. A time stamp may be missing if it came less than an hour before the entry, or after it: the acceptor asks which one was the last and then writes, while the service goes on asking for time stamps. The restored tree has to contain the last checkpoint about as many entries. **If a key is locked** of the last checkpoint or of the one about what came back, the service asks K18 whether it has signed it (4.1). The last one can only make the loss larger. The other one has to show that what came back is genuine, and whoever has the locked key can have made both. Without a record in K18 the epoch begins all the same, because two people decide about it. But nothing looks as if K18 had confirmed it: the log of `k13-checkpoint` has an error, and the new epoch gets `system.checkpoint_key` for each of the two with `confirmed: false` and without a place in the journal. It is written in the same transaction as the checkpoints. When K18 does not answer, nothing is signed yet. When K18 knows the key neither as a published nor as a locked one, nothing is signed at all, and K13 stays halted (L13-15). Then the service signs two trees at once: the restored one, so that every entry that came back stays provable, and the first one of the new epoch. That one gets a time stamp at once and, where a witness is configured, a cosignature. If the entry says less, nothing is signed, and K13 halts.
6. **Two people confirm the new epoch**: they release a halt of the installation (K14 LLD 3.4), after every unit whose database was put back has started again (step 7). After the loss of a whole installation K14 begins with such a halt (K14 LLD 3.8); otherwise people order one first. Until the entry `k14.release` of the second person stands in the new epoch, K13 takes entries only from the components that a release needs: K01, K02, K03, K14, K18, K19 and K22, and its own. All others get `k13.halted.epoch`. K13 goes on saying that it is halted, so `evidence_missing` stays in force. Then it takes entries from everybody, and both halts end with their observation phases. A release from before the new epoch does not count, even if K14 sends its entry later, and neither does one that another unit than `k14` of this installation has written.

   **What the two people read.** As long as the epoch waits, the readiness report of the acceptor (`epoch`) names each checkpoint that K18 does not confirm, with its size. The acceptor knows that from its own question before the epoch began and, after another start, from asking about the last checkpoint again and from `system.checkpoint_key`. If that entry says that K18 has confirmed a checkpoint by then, it is no longer named. The last checkpoint with a time stamp is named too if K18 does not confirm it, but only until another start: no entry has it, because the service does not ask about it. This matters only when it is neither of the other two. Whoever releases the halt then decides to go on with entries of which nobody can prove that they are the ones that were written. They compare them first with checkpoints that were kept outside, or with the last time stamp from before the key can have leaked.
7. The previous epoch stays readable and verifiable up to its restored size, and K13 guards it like the current one: after a start it compares what is left with the first entry of the next epoch, and the patrol reads it, too (3.3). A contradiction there halts K13 as well. If something was wrong with entries that are lost now, that is over. Every audit package lists all epoch transitions (5.2), and the verifier checks them (5.3). **What a component has lost together with the chain, nobody sees**: when its database comes from the same backup, both fit together. For the rules of areas this can give a right back that somebody had taken away. So the policy administrators of every area check the versions in force, and those that are approved; K03 names them in its log (K03 LLD 5.4). They can do that only after the release, because K03 shows no policy sets during a halt, so they do it at once, while the observation still stops all actions ([Restore from a backup](../../operations/restore.md), step 10). Only the number of the epoch tells a component that something can be missing, if it keeps that number in its database; K19 does and then ends all tokens (K19 LLD 6). K05 and K09 repeat what was deleted by themselves, but **the release does not wait for them**: K09 has to write when it repeats a deletion, and K13 takes nothing from it before. Until each of them has repeated everything it answers nothing and works on nothing, so nobody gets to see what was deleted, whether the halt is over or not. They repeat only at a start. So after a restore of their database every instance of K05 and both units of K09 are started again before the halt is released; one that runs on would open with the release (K05 LLD 3.2, K09 LLD 3.4). The same holds for every unit whose database was put back; K18 LLD 6.2 says why for each.

**Why the confirmation comes after the beginning.** Before it nobody could confirm anything: K02 issues no token and K03 decides nothing without an entry in the evidence chain (I-03). The chain therefore opens for these components only, and what they do is recorded in the new epoch from its second entry on. Whoever starts an epoch alone gains nothing by it: no knowledge, no model and no action is reachable, and the entry about the loss stands there for good.

What happened in the lost range cannot be shown from the evidence chain. Effects in target systems in that period are reconciled from the targets' logs where possible (K11 observer, stage 2); the incident is reported to the operator and, from stage 2, to K21.

---

## 7. Failure cases

The codes and the reaction to each are in [`k13-errors.yaml`](../../../contracts/k13-errors.yaml) and, for what every component has, in [`error-reasons.yaml`](../../../contracts/error-reasons.yaml).

| Case | Behaviour |
|---|---|
| Unknown type or field | `k13.invalid.field` (400); the component counts as faulty, report to K15 |
| Component that may not write the type, or that names a principal it has no token of | `k13.forbidden.denied` (403), with `system.refused` |
| A component finds an entry of an exact type that somebody else has written (5.1) | It acts upon nothing, stays closed or keeps its last state, and says so with number, epoch, source and hash of the entry. Waiting does not end that; people have to look at it ([README of the acceptor](../../../services/k13-acceptor/README.md#operations)) |
| A component finds an entry with a version of its type that it does not know (5.1) | The same. This is no attack: a later release has written it. The unit goes on with a release that knows the version |
| Mandatory context missing | `k13.invalid.context` (400) |
| Log not writable | `k13.halted.log` (503); heartbeat to K14 reports `halted` |
| `k13-checkpoint` unreachable | Keep accepting entries. After a start of the acceptor: nothing is taken until log and last checkpoint have been compared, `k13.halted.log` (503); heartbeat to K14 reports `halted` |
| K18 unreachable | Keep accepting entries without personal parts; with personal parts `k13.halted.keys` (503). K13 as a whole stays ready, and K14 hears of no halt. After a start of the acceptor: as if `k13-checkpoint` were unreachable, because the signatures of the last checkpoint cannot be checked |
| Consistency proof fails, an entry does not match its leaf or its row in the index, the log does not contain the last checkpoint after a start, or a new epoch says less about a loss than was signed (6.1) | Immediate halt (`k13.halted.consistency`, 503), report to K14 and K21, no further checkpoints. It stands until the same place is right again, also over a restart (3.3) |
| The key of the last checkpoint is locked, and K18 confirms its signatures (4.1) | K13 goes on. The next checkpoint is by the new key, with `system.checkpoint_key` |
| The key of the last checkpoint is locked or unknown, and K18 has no record of its signatures (4.1) | Immediate halt (`k13.halted.checkpoint_key`, 503), report to K14, no further checkpoints, until K18 confirms. People find out whether the checkpoint was forged or K18 is older than it ([README of k13-checkpoint](../../../services/k13-checkpoint/README.md#operations)). When entries are lost as well, a new epoch can begin from a checkpoint by a **locked** key, and says that K18 does not confirm it (6.1). From one by a key that K18 does not know at all none begins: then only a newer state of K18 helps, and without one this halt has no end (L13-15) |
| An entry cannot be read, and nothing proves that it was changed | Keep accepting entries; notice for the administrator (3.3) |
| Time-stamping service unreachable | Keep working, add stamps later, `system.timestamp.gap` |
| Restore lost entries | `k13.halted.consistency` (503) until the administrator permits a new epoch. Then `k13.halted.epoch` (503) for all who are not needed to confirm it, until two people have done that (6.1). Heartbeat to K14 reports `halted` all the time |
| Duplicate submission with different content | `k13.conflict.idempotency` (409) |

---

## 8. Security

| Threat | Countermeasure |
|---|---|
| Later change or removal | Merkle tree, signed checkpoints, external time stamps, optional witness |
| Rollback of the whole log | Time stamps and witness bind the state externally; check after every restore; a new epoch is signed only if it names at least the loss that the register of the checkpoint service shows, needs two people, and is visible in every audit package (6.1) |
| A checkpoint by somebody who has the signing key | After a halt of the key such a checkpoint counts only when K18 has a record of its signatures (4.1). Limit: whoever can also write into the database of K18 gets around it, and before the halt nobody sees it from inside; time stamps and a witness do |
| Forged entries by a component | `source` only from the K22 certificate; field lists; rules on which component may write which type, and which unit when somebody acts upon the entries (2.2). Readers and the verifier check the source again |
| Personal data in the evidence chain | Field lists, personal parts only encrypted, canary tests |
| Evaluation of people | Index by pseudonym only for K17; queries are themselves recorded |

---

## 9. Tests

| Kind | Content |
|---|---|
| Contract tests | `k13.evidence.v1` with all consumers from the catalogue |
| Properties | No confirmation without a durable sequence number; proofs hold for random sequences; hash unchanged after key destruction |
| Canary values | Test data with IBANs, email addresses and names in all fields; expected: rejection, or only as a personal part |
| Failure | Switch off log, K18 and time-stamping service one at a time; expected per section 7 |
| Tampering | Change or delete an entry in storage; expected: consistency check fires, halt |
| Trust | Writer with a revoked or foreign certificate refused; writer type rules for `t.step` (only its catalogued writers K01, K05, K09, K10, K11, the components that consume step tokens) and `t.plan` (only K02) |
| Restore | Backup, more entries, checkpoint time-stamped, restore; expected: halt; a new epoch only with a permission, with the lost range in `system.restore`; until two people have released the halt only the components of a release can write; a first entry that says less than was signed halts K13; entries, searches, proofs and keys of the epoch before still hold, and a change there halts K13; the verifier accepts the transition and rejects a forged one; restore without loss continues the tree (E0-7 of ADR-0032) |
| Verifier | Packages from CI are verified by the tool; additionally with a third-party tool for C2SP formats |
| Performance | 2,000 entries per second, 95th percentile ≤ 50 ms |

---

## 10. Open points

| No. | Question | Proposal |
|---|---|---|
| L13-1 | Which S3-compatible object storage in the `standard` profile? | Choose together with the K09 LLD (originals need it too) |
| L13-2 | Retention class per event type | Every type `standard` (3 years) by default; the installation assigns types to `short` or `long` and sets the periods per legal situation; check with the first customer |
| L13-3 | Time-stamping service: contract and costs | Provider rule decided (EU trusted list, SK ID Solutions as fallback); fix contract and quota before the pilot |
| L13-4 | Witness at the customer as a product feature | Build only on demand |
| L13-5 | Entries a component writes on its own account have no area, so nobody can read them with `audit.read`: `w.ingest` for a source of one area, the end of a call to a model whose token does not count any more (`f.model`, K10 LLD 3.6), everything K02, K14, K18 and K22 write, and K13's own entries about restores and time stamps | Two steps. (1) What belongs to an area: the writer names the area when there is no token, checked against what it may write for; decide with the K09 write path. (2) What belongs to the installation, such as keys, certificates, halts and restores: an `AuditScope` for the installation as a whole, which only a second, named group may read, because it shows what happens in every area. Until this is decided only the component whose units wrote such an entry can read it |
| L13-6 | An audit package without personal parts cannot prove what an entry with such parts says: its leaf covers the encrypted parts, and the name of their ring holds the pseudonym of the person | The leaf covers a hash of each part instead of the part. The parts stand beside the log, where they can also be deleted and not only made unreadable. This changes what a leaf is, so it has to be decided before the first installation. Until then such entries are marked, and the verifier says that they are not proven |
| L13-7 | With which key K13 signs an audit package. K18 has no purpose for it | A purpose `k13.audit-package` with both algorithms, like `k13.checkpoint`, and the signature as a second file of the archive. It proves that K13 has made the selection; everything else in a package proves itself |
| L13-8 | Solved: after an emergency rotation of `k13.checkpoint` nobody could check the last checkpoint. Nothing more was signed, and an acceptor that started took nothing | K18 lists the locked keys and confirms what it has signed with them, and K13 goes on from such a checkpoint (4.1). A time stamp was the first idea; it proves when a checkpoint was made, but not by whom |
| L13-9 | A restore to a state before the previous change of epoch. The chain then needs an epoch with a number after that one, but its first entry can only say what is lost of one epoch | Refuse it as long as nobody needs it, and make a backup right after every change of epoch, so that there is always a later one. If it is needed: the new epoch begins with one `system.restore` for each epoch that has lost entries |
| L13-10 | A volume has lost only the last round, a checkpoint is about it already, and the index still has its content. K13 then halts and needs a new epoch, although the entries are still there | Compute the tree with that content. If the checkpoint has the same root, finish the round as after a failure (3.1), and the epoch goes on. This needs a volume that loses what it has confirmed; build it when that has happened |
| L13-11 | Solved: K18 knew a switch by the number of its entry, and compared numbers to see whether a destruction came after a version of a secret. In a new epoch a feature could not be switched off, and a destruction did not count | K18 knows an entry by its hash (K18 LLD part 2, 4.5, and part 3, 4.3) |
| L13-12 | Solved: K05, K09, K18 and K19 looked only at the current epoch for what they have proven. After a loss, a conversation, a document or the value of a secret could be there again that was destroyed, a feature could be on again that was switched off, and K19 did not see that its ledger lacked a token | They read all epochs since the last entry they know (5.1). What the chain itself has lost, nobody can repeat (6.1, step 7) |
| L13-13 | The time of an entry comes from the clock of K13, and K05, K09, K17, K18 and K19 choose by it which entries they read again. If the clock runs ahead for a while, or is set back, by more than the overlap of a component (an hour in K18, 70 minutes in K19, a day in K05 and K09), a component can leave out entries that it does not know, or meet a later entry without the one before it. K17 names the keys of an erasure since the year of the first entry (K17 LLD 3.4); if the clock was ahead over the turn of a year then, it leaves out the year before | K13 could refuse to go on when its clock is behind the last entry, or never let the time of an entry be before that of the entry before. It needs a decision what a halt because of a clock would cost |
| L13-14 | The rules for versions (2.2, 5.1, 5.3) are a proposal. They are built for the catalogue, K13, the readers and the verifier. There is no release yet, so nothing has been compared with one. CI sees two releases that follow each other: a next version that was published, given up and used again later with another form is not found. A reader knows the number of the next version from the catalogue, and nothing checks that its code understands it. K01, K02, K14 and K18 do not keep the version of all entries that wait (11). The test of an update with only K13 new, and with only K13 old, does not exist (K18 LLD 8) | Before an exact type gets its first next version: each call that reads entries names the highest version that its code understands, and a test fails when the catalogue knows a higher one, because a deletion that is misread is worse than a stop. The test of an update comes with the second release, because it needs two |
| L13-15 | The last checkpoint is by a key that K18 knows neither as published nor as locked. That is so when K18 and its key store were put back to a time before the key was made and there is no newer backup, for example after the loss of everything soon after an emergency rotation. K13 then halts with `checkpoint_key` and has no way out: no new epoch begins either, because nobody can check the signatures of the last checkpoint | Keep halting. A way out could be that two people accept an unconfirmed checkpoint, with the reason in the evidence chain, as they confirm a new epoch: an entry that names the checkpoint, its keys and both people, and that the audit package and the verifier show. The public keys would have to come from outside, for example from a checkpoint or an audit package that was kept there. Build it only when this is decided |
| L13-16 | The reason `checkpoint_key` of `k13.halted` opens no incident. K21 opens one only for `consistency`, although a last checkpoint that K18 does not know is as serious as a broken chain. People hear of it from the halt of the platform and from the alert | K21 opens an incident for `checkpoint_key`, too (L21-9) |
| L13-17 | As long as the tree does not grow, `k13-checkpoint` has nothing to sign and does not look at the keys of the last checkpoint. So `signing` can say `ready` although K18 has locked a key of it and has no record of its signatures | Mostly harmless: the lock is an entry of its own, so the tree grows, and the next look finds it out; the acceptor asks at every start. If it matters, look at the keys once a minute also without a new entry. Then an answer that K18 does not give makes the state `delayed` although nothing is due |

---

## 11. Deviations

Where the code knowingly differs from this design (guideline 4).

| Design | Code | Why |
|---|---|---|
| Tessera's data is encrypted with `k13.data` (6) | Volume and database rely on the platform's encryption at rest; `k13.data` is not used | K13 must take entries while K18 cannot be reached (7), and Tessera has no place for encryption. Entries hold no personal data in plaintext (2.3) |
| On a store without Ed25519 the classical half of a dual signature is ES256 (K18 LLD 3) | Checkpoints are signed with Ed25519 and ML-DSA-65 only; with another key nothing is signed, and the error says why | C2SP advises against ECDSA in notes, and no such store has been connected yet |
| Object storage in the profile `standard` (6) | Files on a volume in every profile | Tessera 1.0 has drivers for files, MySQL, AWS (S3 with MySQL) and Google Cloud, none for S3 with PostgreSQL (L13-1) |
| External verifiers read tiles over HTTP (5.1) | Tiles are not served; the proof operations answer for every size the tree had | The paths of C2SP `tlog-tiles` (`/tile/<level>/<index>`, any depth) cannot be written as OpenAPI paths, and a verifier learns the same from the proofs. Serving them comes with the first consumer |
| K13 opens personal parts for K17 and ends them with their period (2.3) | They are written, and opened only to recognise a repeat. Every type has the class of the catalogue | Reading them comes with the audit packages, the only answer that has them; ending them comes with K17's legal holds; classes per installation are open (L13-2) |
| Two checkpoint services, one active by leader election (6) | Both may work at the same time | The register takes only one successor of each checkpoint, so the slower one's is dropped and two never contradict each other. That needs no election and no rule for a leader that is slow |
| Certificates of time-stamping services are checked against the EU trusted list (4.2) | They are checked against the certificates in the configuration, which the administrator takes from the trusted list. Whether one was revoked is not asked | The lists are XML signed with XAdES, and no library for that is approved (ADR-0041). A provider that loses its status has to be taken out of the configuration |
| Connections are post-quantum TLS (guideline 7.4) | Time-stamping services are asked over HTTP without TLS; with `https` only those answer whose TLS is post-quantum. External party: the chosen service. Use is counted by the entries `k13.timestamp`. Review by 30 Jun 2027 | They offer RFC 3161 over HTTP, and where they have TLS it is classical. The question is a hash and a random number, and the answer proves itself by its signature. Somebody in between can keep it away, which is a gap, but cannot make one |
| Two people confirm a new epoch before it begins, and its first entry says so (ADR-0032, decision 3 and consequences) | They confirm it right after the beginning, and the entry `k14.release` says so (6.1) | Before the beginning nobody can sign in and nothing can be decided. The rule itself stays: without two people nobody but the components of a release can write |
| A time stamp on demand for audit packages (4.2) | Only the regular ones | Comes with the audit packages |
| An audit package is signed (5.2), and the verifier can sign its report (5.3) | Neither is | L13-7. A report is as good as the computer it was made on; whoever doubts it checks the package again |
| The verifier checks time stamps against the EU trusted list (5.3) | Against the certificates that the reader takes from it | As for K13 itself: the lists are XML signed with XAdES |
| An entry that waits is sent with the version with which it was made (5.1) | K01 (ended sessions), K14 and K18 (journal, destroyed keys) do not keep the version yet and send the one of their own release | No installation is updated before the first release. K14 has its waiting entries in the replicated book, where every node has to come to the same content |
| Two or more acceptors in the profile `standard` (1, 6) | One acceptor; a second one on the same volume does not start | `previous` needs one writer (3.1), and a volume has one owner. A standby with a leader election comes with the profile |
