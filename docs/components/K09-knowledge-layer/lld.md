# K09 Knowledge layer: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Part 2** | [lld-connectors.md](lld-connectors.md): connectors |
| **Contracts** | [`k09-retrieval.openapi.yaml`](../../../contracts/k09-retrieval.openapi.yaml) with [`k09-retrieval.schemas.yaml`](../../../contracts/k09-retrieval.schemas.yaml), [`k09-availability.openapi.yaml`](../../../contracts/k09-availability.openapi.yaml), [`k09-ingest.openapi.yaml`](../../../contracts/k09-ingest.openapi.yaml), [`k09-connector.openapi.yaml`](../../../contracts/k09-connector.openapi.yaml), [`k09-events.asyncapi.yaml`](../../../contracts/k09-events.asyncapi.yaml), [`k09-errors.yaml`](../../../contracts/k09-errors.yaml); evidence types `w.*`, `f.retrieval.evidence`, `k09.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  subgraph Sources
    S1[Microsoft Graph] 
    S2[WebDAV, IMAP, Git, S3]
    S3[REST/OpenAPI, OData, MCP]
  end
  CW[Connector workers<br/>one deployment per source] -- k09.connector.v1 --- S1 & S2 & S3
  CW -- k09.ingest.v1 --> IN[Ingest service]
  IN --> OS[(Originals<br/>S3 API)]
  IN --> MD[(Metadata, rights, provenance,<br/>statements, deletion log<br/>PostgreSQL)]
  IN --> Q[Derivation queue]
  Q --> EX[Extraction<br/>Apache Tika, Tesseract]
  EX --> FT[(Full text<br/>OpenSearch)]
  EX -->|embeddings via K10| VX[(Vectors<br/>Qdrant)]
  K05[K05, K06, K12] -- k09.retrieval.v1 --> R[Retrieval service]
  R --> FT & VX & MD
  R -- live search --> CW
  R -- batch per hit --> K03[K03]
  R & IN -->|evidence| K13[K13]
```

| Building block | Task | Technology |
|---|---|---|
| Connector workers | Sync (full, delta, change notifications), rights take-over, live search and fetch | Go; one deployment per configured source; own egress list |
| Ingest service | Accept originals, encrypt, store, write `w.ingest`, schedule derivation | Go |
| Originals | Revisions of originals, content-addressed, encrypted with `k09.data` | S3 API; Garage (AGPL-3.0) or Ceph RGW on-premises, an S3-compatible service at site A; Mnemosarch adapter optional |
| Metadata | Objects, revisions, rights, provenance, statements, deletion log, sources | PostgreSQL (CloudNativePG) |
| Extraction | Text and structure from formats; OCR | Apache Tika server (Apache-2.0), Tesseract (Apache-2.0) |
| Full text | BM25 search with language analysis (German, English, identifiers) | OpenSearch (Apache-2.0), one index per area |
| Vectors | Dense search over passages | Qdrant (Apache-2.0), one collection per area and generation, whose vectors come from one embedding model |
| Retrieval service | Snapshot, hybrid search, live search, K03 batch, evidence | Go |

MinIO is not used: its community edition went into maintenance mode in 2025. The originals adapter speaks only the S3 API, so the store can be exchanged per site.

**Language (ADR-0001):** Go, like K02, K03 and K13; Microsoft Graph SDK for Go (MIT) is available. Extraction runs as a separate Java service (Tika) behind an internal API.

### 1.1 Units and stores

| Unit | Certificate | Answers | Writes |
|---|---|---|---|
| `k09-retrieval` | `k09` | `k09.retrieval.v1`, `k09.availability.v1` | Sources, spaces, statements, erasures |
| `k09-ingest` | `k09-ingest` | `k09.ingest.v1` | Objects, revisions, rights, deletions; with its derivation workers passages, derivatives and both indexes |
| `k09-connector-<name>` | The same name | `k09.connector.v1` | Nothing; it delivers over `k09.ingest.v1` |

- The two central units use **one database**. Its tables and the clients of the other stores are in the library `libs/go-knowledge`, which K09 owns, so that both units mean the same by every row and every index field (guideline 1.4). No other component reaches the database or a store.
- The originals store, OpenSearch, Qdrant and Tika are programs that are not ours. Each has its own certificate and stands behind a companion that admits only the units of K09: `k09-originals`, `k09-search`, `k09-vectors`, `k09-extraction`.
- The derivation workers run in `k09-ingest`, with their own bound on parallel work: they need the same stores and keys, and more instances of the unit mean more workers. A unit of their own, should they have to be scaled apart from the entrance, is a matter of wiring.

---

## 2. Data model

### 2.1 Objects, revisions, anchors

| Entity | Fields | Notes |
|---|---|---|
| `source` | id, area, space, standard, connector (workload name), connector config ref, rights mode (`taken_over`, `mapped`, `live_only`, `row_owner`), mapping with its version, max rights age, writers, state, complete until | One configured source per connector deployment |
| `space` | id, area, name, data class, writers and readers (group ids) | 2.3 |
| `object` | id, source, external id with its hash, area, container, sensitivity label, current revision, rights version, confirmed at, deletion | External id unique per source; after a deletion only its hash stays |
| `revision` | object, number, content hash (`sha256:`), size, media type, store key, wrapped data key with key ref, title and link (encrypted with it), created, ingest evidence | Immutable; stored within the object under the hash of its encrypted form, which says nothing about the content |
| `rights` | object, version, readers (group ids), reader persons (pseudonyms), owner, stale | Versioned; each hit is decided against the version in the snapshot |
| `passage` | id, revision, index generation, position, anchor (character range, page), hash of its text and element path, language, state (`current`, `replaced`, `retired`) | Unit of evidence, 3.1. Its text and path are only in the indexes; a passage whose hash differs is never released. The title and link that the indexes hold with it are checked against a hash of the object. Its ID follows from revision, range, path and text, so it stays the same when an index is built anew |
| `derivative` | id, kind (`fulltext`, `vector`, `statement`, `glossary`), generator and version, input revisions (≥ 1), whether all of the inputs could be read, state (`valid`, `invalid`), created | Provenance: every derivative names all inputs |
| `deletion_log` | sequence, object or revision, reason (`source_deleted`, `erasure`, `retention`, `admin`), time, evidence | Append-only; replayed after a restore |

### 2.2 Statements

| Field | Meaning |
|---|---|
| id, area, text, language | The statement itself |
| status | In force are `proposal`, `proven`, `reviewed`, `authoritative` (HLD 4), each worth more than the one before; `proven` is set only by K12. `invalid` and `rejected` are not |
| origin | `generated` (by an agent or model) or `human` |
| sources | Passages that support it (mandatory), in the order of its author |
| owners | People responsible for it; unless named, its author |
| valid_from, valid_until | Validity |
| second_review | The last decision of a second person: who, when and why; required for `reviewed` and above |
| relations | `supports`, `contradicts`, `replaces`, `related` to other statements |
| space, scope | Knowledge space it belongs to (2.3); groups that may read it, by default the readers of the space |
| data class | The highest class that its sources have now; never above that of its space |

A model proposal never becomes `reviewed` by itself; a person creates a new statement with `origin=human` that `replaces` the proposal (Mnemosarch pattern). Statements are derivatives: if a source passage is deleted, the statement becomes `invalid` and its owners are notified (event `k09.statement.changed` names them).

**Writing.** The token needs the scope `write:knowledge` or `write:space/<id>`, which K09 checks itself for a person (4.1), and K03 decides `write` on the space. It is asked about a space that does not exist as well, so a refusal does not tell that. The author must be allowed to read every passage and every statement that the new one names, as if they followed a citation; anything else counts as not found. Of a statement only status and review change. Whoever wants to say something else writes a new one that replaces it.

**Reading.** K03 decides about a statement as about a document (4.1), with its data class, its groups or else the readers of its space, and its owners as persons. The right to write gives no right to read. A relation to a statement that the person may not read is left out; the IDs of its sources are all there, because a statement is worth nothing without its grounds, but they open only what the person may read. The data class is found anew each time: once a source has a higher class than the space may have, nobody gets the statement any more.

**List.** `GET /v1/statements` returns page after page what each person may read, the newest statements first, whatever their status. Every statement on it has its own decision and its own entry in the evidence chain, as if somebody had opened it. The list tells nobody that it leaves something out:

- K09 goes on reading until a page is full or nothing is left, so its length says nothing about denied statements. Only an empty page is the end. K03 decides 200 statements at a time, whatever the limit.
- `after` is only a place in the order. It works the same with a statement that the person may not read, that was erased, or that never was.
- Every answer leaves at a full half second, like one without a hit (4.1). If the deadline of the call ends first, that is an error, never a shorter list. Whoever may read very few of very many statements waits for several half seconds; how many that are says roughly how much K09 has gone through, but not what.

With `about`, the full-text index finds statements by their words, the best first and at most 200 before K03 decides; only those in force are in it. The list does not search by meaning: a model that is away for a moment would change the order between two pages. If the index does not answer, there is no list. `after` must then be a statement that the search still finds for the person; any other one is refused with the same words, whatever the reason.

**Second review.** A person who may write in the space, but not the author, raises the statement of a person to `reviewed` or `authoritative`, or rejects any that is in force. One of a model they can only reject.

**Replacing.** A statement takes the place of at most one other, in the same space. It does so as soon as its own status is worth at least as much: a proposal replaces a proposal at once, but what was reviewed only with a second review of its own. The other one is `invalid` from then on.

**Proof and end.** Every change has its entry `k09.statement` before it takes effect, and its event `k09.statement.changed`. That includes the end with the deletion of a source, whichever unit deletes it. If the source was erased, the text and the justification of the review go with it, because the erased content can be in them as well, and nobody gets the statement any more. If only its source has deleted it, the text stays, marked as `invalid`.

**In the indexes.** Each statement is a passage of its own, whose object is the statement itself; instead of a source it has its space. A worker puts it into both indexes after the change that created it, and takes it out once it has ended (3.1). Its status is not in there, because it changes: the metadata say what it is worth. K10 gets its text under its data class of that moment.

**Texts.** Text and justification are encrypted under `k09.data` in the database; the indexes hold the text like that of a passage. The answer that K09 keeps for a repeated request is without the text.

### 2.3 Knowledge spaces

A **knowledge space** is a named part of the knowledge of an area: the sources assigned to it, and the statements about them. It exists for three things:

- **Narrowing:** a delegation can be limited to it (`read:space/<id>`, K03 LLD 3.2), and a request can name spaces within its token.
- **Writing:** its `writers` may create and review statements there (K03 rule `default.write.space-writers`).
- **Reading statements:** its `readers` see the statements of the space that name no groups of their own. Readers of a space get no right to the content of its sources; there the rights of the source decide.

A source belongs to one space or to none. A token for `read:knowledge` covers both, one for a space only what belongs to it. The registry refers to spaces (K04 LLD 2.1); K09 keeps them.

### 2.4 Setting up sources and spaces

An administrator of the area sets up a source with `POST /v1/sources` and a space with `PUT /v1/spaces/{space}`, through K01. K03 decides `knowledge.manage` on `KnowledgeScope` `source/<id>` or `space/<id>`; agents never can. Each change is evidenced (`k09.source`, `k09.space`) before it applies. The connector's deployment follows through GitOps and holds the certificate that the source names as `connector`: only this workload delivers for the source, whatever source it names in a call.

K09 refuses a configuration that contradicts itself (`k09.invalid.source`): `trust: internal` with `writers: external` (ADR-0037), `mapped` without a mapping, a maximum rights age above that of the source's default data class (ADR-0035), `live_only` for a standard that cannot be asked (3.2), or a data class and a label mapping the catalogue does not have. The name and the connector of a source are its own. A stopped source delivers nothing, and nothing of it is released.

A change names only what it changes: a missing member keeps its value, `remove` takes a setting away, and a mapping replaces the whole one before it. Everything applies to every item at once, also to those that K09 has already; only another `organisation_group` reaches an item when its connector has read the rights again. A source can always be stopped, also one that does not fit the catalogue any more. The entry `k09.source` has a hash over all settings (`mapping_hash`), so that a configuration can be proven later. A request that changes nothing leaves no entry.

| State of a source | Meaning |
|---|---|
| `configured` | Its connector has not reported yet |
| `syncing` | The connector has reported, but no full sync is complete |
| `ready` | In step with its source |
| `degraded` | The connector has been silent for longer than the rights of the source may age, so its content drops out (3.2) |
| `stopped` | An administrator has stopped it |

---

## 3. W: Ingest

### 3.1 Flow

1. The connector worker reads a changed item (delta or notification), fetches content and rights.
2. It calls `POST /v1/items` (k09.ingest.v1) with metadata, rights and the content.
3. The ingest service checks that the source belongs to the calling worker, finds the data class (the label of the item through the source's label mapping, else the default of the source, else that of the K03 catalogue; K09 keeps the label, and the class follows from it again whenever somebody asks), hashes the content, encrypts it with a new data key under `k09.data` (K18), and stores it under the hash of its encrypted form. A label nobody can translate is refused instead of guessed, and `personal-special` is never stored.
4. It writes `w.ingest` to K13 and only then commits the revision, its rights and its derivation job in one transaction (I-03). What is the same as before changes nothing and leaves no entry. When the content is the same but its label, container, author, title, link, media type or language is not, the revision stays and `w.ingest` is written again; the text is derived anew when the indexes hold what has changed. The object can be found as soon as its text is in the index.
5. Derivation jobs run: extraction → passages → full-text index; embeddings via K10 (`model.use` with the object's data class; if no admitted embedding model is allowed for the data class, the object is indexed full-text only); each derivative writes `w.derivative`.

Embedding is a job of its own with its own workers, so that K10 can be away while full text goes on, and so is putting a statement into the indexes (2.2). The queue has a bound, for which vectors do not count, because an object is found without them, and neither do statements, which do not come from a connector: when more jobs wait than the installation allows, the ingest service takes nothing new and answers `k09.unavailable.overloaded`; the worker continues later from its last confirmed item.

**From text to passages.** Tika answers with the text as XHTML, for the item and for everything packed into it. K09 reads headings, paragraphs and rows of tables from it, each with its page, slide or sheet, and puts consecutive ones together to passages of at most 1,200 characters. A passage never goes beyond a section, a page or a part of the item, e.g. an attachment; a longer paragraph is divided at a line end, else after a sentence, else between words. Its element path names the part and the headings above it. The range counts the characters of all blocks joined by line breaks. What cannot be read of an item is missing, and the derivative says so.

**Order of the steps.** The worker puts the new passages into the index, then writes `w.derivative` and makes them the current ones in one transaction, and only then hides those they replace. Until that transaction nobody releases the new ones, because the metadata do not know them. Passages of earlier states stay in the index for citations, but no search finds them. When the item has changed again or is deleted meanwhile, the result is dropped, because that change has ordered work of its own.

**Work that fails.** Every worker takes the job that has waited longest and has it for ten minutes; when the unit ends over it, somebody else gets it afterwards. Nobody else works on the same job meanwhile: when it is ordered again, for example because the title has changed, it starts anew after the attempt that is under way. Every job says until when its last attempt can still write a text to an index, also after that attempt has failed.

| What happens | Reaction |
|---|---|
| A halt covers the work, or K13, K18, the database or a program that the work needs is away | The job goes back, and no attempt is counted. The worker looks again every five seconds, as long as it takes |
| The work fails otherwise, or it does not end within nine minutes | Again after 1, 5 and 25 minutes and 2 hours. After five attempts the job is given up: the object has no passages of this revision, and an administrator sees it in the measurement `work.given_up` and in the log. A new delivery that changes the item orders the work again, and so does an administrator (below) |
| The original itself is broken, protected or too large to be read | Given up at once with the reason `unreadable` |
| A deleted object, or a statement that has ended, cannot be taken out of a store | Again and again, at the latest every two hours; never given up |

**Ordering it again.** `GET /v1/indexes` tells the administrators of an area which generation of the indexes is in use, how much work of each kind is left, and what was given up: how much, of which source or knowledge space, and why. It names no item, because the right to look after an area is no right to read in it. `POST /v1/indexes/repeats` orders this work again with all its attempts, all of it or only that of one kind, source or reason. It is for the time after the reason is gone, e.g. a program was repaired; an original that is broken is given up again at once. K03 decides `knowledge.manage` on `KnowledgeScope` `area/<area>` for both, so the same people do it who set up the sources (2.4), and never an agent. The entry `k09.index` says who ordered how much again. Work that was given up for an earlier revision is forgotten when the next one orders its own.

Unknown formats are kept as originals but not indexed (Mnemosarch pattern).

**Vectors.** The job is ordered in the same transaction that makes the passages current. The model gets title, element path and text of a passage, up to 64 passages at a time, and passages that have their vectors already are left out, so a long object takes as many turns as it needs. When all passages have one, `w.derivative` with the kind `vector` is written, and the vectors of earlier states are deleted: citations need only the text.

- **One model per generation.** Vectors of two models cannot be compared. For the first object of a generation K09 lets K10 choose a model for content without a label (the default class of the K03 catalogue); its name and its dimensions stay with the generation. Questions go to the same model under the same class, because nobody has said how much the words of a question need to be protected.
- **On whose behalf.** K09 asks K10 with a token of its own (K02 LLD 7.3) for the area of the object and under the purpose `ingest`, because K03 decides nothing under a system purpose. K02 must know the workload `k09-ingest` with every area that has sources.
- **Refused.** When no model may be used for the class of an object, it is found by its words only. Nothing counts as failed; the measurement `work.refused` says how many objects and statements wait for a model. K09 remembers the refusal, so that a full sync does not ask for every object.
- **When a model comes later.** K09 follows the events after which K10 may answer otherwise: a provider or model that was added or changed, new routing rules of an area (`k10.events.v1`), and the admission of a model (`k04.events.v1`). Each of them ends every remembered refusal and gives all refused work its next turn at once, after an admission 65 seconds later, because K10 and K03 may keep the answer of K04 for a minute. The change has a number in the metadata. Work that was refused under an earlier number than the current one does not wait, so nothing is missed when an event comes during a question. The events are only a hint: whether a model may be used says K10 with its next answer. For what no event tells, e.g. a new policy in K03, and for an event that got lost, a refusal is forgotten after an hour, and the object is tried again after a day.

**Several workers, one item.** Deliveries of one item take effect one after the other. A delivery is prepared outside of the transaction, because K02, K18 and the store take their time; when another change of the item was faster, it is prepared again, at most three times, and then refused as `k09.unavailable.overloaded`.

### 3.2 Rights take-over per standard (ADR-0003)

| Standard | Indexing rights | Live retrieval | Default mode |
|---|---|---|---|
| **Microsoft Graph** (SharePoint, OneDrive, Teams files) | `driveItem` permissions: groups and users, mapped to K02 group ids and pseudonyms; sharing links "anyone in organisation" → area group; anonymous links → not indexed | Yes, On-Behalf-Of; Graph search and item fetch in the user context | `taken_over` plus live |
| Microsoft Graph mail, calendar | Owner only (reader person = mailbox owner); shared mailboxes → configured group | Yes: interactive runs On-Behalf-Of; scheduled runs through the application permission narrowed by Exchange RBAC for Applications, own mailbox only | `live_only` by default; indexing per mailbox only on request of the owner |
| Microsoft Graph Teams messages | Channel membership → Microsoft 365 group | Yes | `taken_over` |
| WebDAV | WebDAV ACL (RFC 3744) where the server offers it | With the user's credentials only if the server accepts the IDM's tokens | `taken_over` if ACLs exist, else `mapped` |
| IMAP | Mailbox owner | No | `mapped` (owner) |
| Git | Repository level from the hosting API (teams, collaborators) or a configured group | No | `mapped` |
| S3 | Bucket or prefix → configured group | No | `mapped` |
| Files (ADR-0044) | Directory at the top → configured group | No | `mapped` |
| OData | Not standardised | If the service accepts the user's token | `live_only`, or `mapped` per entity set |
| REST with OpenAPI | Not standardised | If the service accepts the user's token (OAuth) | `live_only` |
| MCP | Not standardised | MCP server called with an exchanged token (intermediary pattern) | `live_only` |

**`row_owner`** (ADR-0023) is for systems of per-employee records (HR, payroll, contracts) that have no rights a connector could take over: one field of each record (e.g. `employee_id`) is mapped to a K02 person through an IdP attribute (e.g. Entra `employeeId`); only that person is a reader, and agents acting for that person within their delegation. Records whose field maps to no active person are readable by no one through Mycelvion. Fields of GDPR Art. 9 (e.g. sick-leave reasons) get the data class `personal-special` and are never indexed; the connector reads them live only. Each hit carries its subject (the mapped person) for the disclosure check in K01.

A source with a standard that cannot be asked live is never asked, whatever its setting `live` says, and it does not count as one that did not answer (4.2).

`mapped` means an administrator assigns groups per source, bucket, repository or entity set. Every mapping is a K03-checked administration action and appears in the evidence entry of each ingest (`rights_mode`). If neither `taken_over` nor `mapped` is configured, the source is `live_only`.

**Who the readers are:**

| Mode | Readers of an item |
|---|---|
| `taken_over` | The groups and people the source names, by their ID at the IDM. K02 knows groups by the same ID (K02 LLD 6.3) and gives the pseudonyms of the people (`resolvePeople`); somebody K02 does not know becomes no reader, and the connector learns how many. If the source opens the item to the whole organisation, the group the administrator named for that (`organisation_group`) is a reader; without such a group the opening gives nobody a right |
| `mapped` | The groups the mapping of the source gives the item's container **at the moment of the question**. A changed mapping therefore applies to every item at once; its version is the rights version in the evidence. The container `*` stands for every one that is not named; a container without a mapping has no readers |
| `row_owner` | The person the record belongs to |

**Rights freshness (ADR-0035):** for `taken_over` sources the data class sets the maximum rights age and the live check rule (`k03.catalogues.v1`): `public` 24 h, `internal` 4 h, `confidential` 1 h with a live check where the source supports it, `restricted` 15 min and always a live check; `personal-special` is never indexed. A source's `max_rights_age` may only be shorter. `mapped` sources keep their own age (default 7 d), because their readers are resolved through K02 groups at decision time. The age counts from the moment the source last confirmed the rights: when the connector delivered them, or when it reported that K09 has every change of the source up to a time, sharing included (`complete_until` of the sync state). A connector whose source does not report changes of sharing cannot say that; its rights age from the moment they were read. Objects whose rights are older than the limit are treated as not indexed: the retrieval service checks or fetches them live (where possible) or drops them.

**Rights that come late** change nothing: when a worker read the rights of an item (`taken_at`) before those K09 has, they may be the ones that were taken away since.

**Pending revocations:** when a connector learns that an item's rights changed (change notification, or a delta entry about sharing) and has not yet read them, it calls `updateRights` with `stale: true` at once. K09 stores a rights version without readers; until the new rights arrive, the item is released only after a live check, or not at all, whatever its data class.

### 3.3 Microsoft Graph specifics (ADR-0015)

- **Scope in stage 1:** SharePoint and OneDrive files, Teams channel messages and files, mail and calendar live only.
- **Change tracking:** change notifications (webhooks) where available, plus delta queries every 15 minutes as a safety net; full re-sync weekly. Delta queries request sharing changes, so that permission changes arrive with them; a notification or delta entry about permissions marks the item's rights stale before they are re-read (3.2).
- **Throttling:** honour `Retry-After`; at most 4 concurrent requests per tenant and resource type (configurable); exponential back-off; JSON batching for permission reads.
- **Credentials:** K09 holds them; agents never do (I-22). Application permissions for indexing (`Sites.Selected` where possible, so the customer grants site by site). Live retrieval in **interactive** runs uses delegated permissions via On-Behalf-Of with the person's live session (K02 LLD 5.6). Live retrieval in **scheduled** runs (standing orders) uses an application permission the customer narrows: Exchange Online RBAC for Applications with a management scope containing only the mailboxes of people enrolled for standing orders, `Sites.Selected` for files. K09 then reads only resources the order's signer owns, so the person-level check is Mycelvion's (K03 with K09's rights mapping), not Microsoft's.

### 3.4 Deletion (I-09)

1. The connector reports a deletion (`DELETE /v1/items/{source}/{external_id}`); K17 erasure arrives via the retrieval API with `audit` purpose (see below).
2. The object is marked deleted and the deletion log entry is written together with `w.deletion` in K13. From this moment the retrieval service excludes it (the deletion watermark is part of every snapshot). Deletions get consecutive numbers one after the other, so whoever knows the watermark knows that nothing before it is missing.
3. Derivatives that name the object as input are invalidated, including those with several inputs; statements become `invalid`, each with a proof and an event of its own (2.2).
4. Event `k09.original.deleted` and `k09.derivative.invalidated` go out; K12 removes learned entries that reference them, K05 the claims of kept answers that rest on them (K05 LLD 3.4). Whoever missed events or was restored reads the deletions after a number from `GET /v1/deletions`; each names the statements that became invalid with it. That log does not name a statement that was rejected or replaced; whoever cites one learns it from `k09.statement.changed`, or by comparing (below).
5. With the deletion itself the metadata lose the name of the item, its readers, and the wrapped data keys, titles and links of all its revisions. Index entries, vectors and the stored originals are removed by a worker (3.1), once no attempt at a derivation of the object can write any more: none that has begun while the deletion was under way, and none that has failed or was stopped, because the index can still carry out its last request. That takes ten minutes at most. Until then a text that came into an index late can be there, but nobody releases it, because the metadata do not know it. Every revision has a data key of its own; without its wrapped form nobody opens a copy of the original that is left in a backup of the store. A backup of the database holds the wrapped key until the backup expires, and the replay (6) deletes it again after a restore.
6. **After a restore**, the deletions that the database lost are replayed before the units open: at every start each unit asks K13 for its own `w.deletion` entries since the last deletion before which no number is missing, with an overlap of one day and over all epochs of the chain (K13 LLD 5.1). This start stays in the database until the replay is finished, because each deletion that is brought back moves the last number without a gap. A deletion that was in effect gets its number and its proof back, also when the database does not know its object any more, and it is announced again. Such an object is looked for in the indexes of every area. As long as K13 does not answer, or a number is missing that the chain does not have either, the unit is not ready and answers `k09.halted.deletions`. K13 shows each unit the entries of both, and only these two may write the type: not a connector, and not the companion of a program that K09 uses (K13 LLD 2.2). The entry names the object but not its area, because K09 deletes on the word of a source or of K17 and not of a person; both units work for all areas, so there is nothing to compare. An entry by anybody else ends the replay before anything is deleted, and the unit stays closed. But a unit compares only at its start, so a restore of the database ends with a start of both units, before the halt is released (K18 LLD 6.2). The release does not wait for the end of their replay: after a loss in the chain K13 takes no entry from K09 before two people have released the halt (K13 LLD 6.1), and a replay that has to write one would never end. What protects is the unit itself: until its replay is done it answers no request and its workers stand still, during the halt and after it. Statements and reviews that were written after the backup are lost; their entries in K13 tell who has to write them again.

**What an index holds of nothing.** A text can stay in an index although its object is gone: one that came after a backup (6), one of which a request of a failed attempt was carried out very late, or one from the time before the removal waited for every attempt (5). Nobody finds or gets it, but an erasure is not complete as long as it is there. So `k09-ingest` goes through both indexes of every generation once a day. What belongs neither to an object nor to a statement in force, and has no work of its own, gets a removal as in step 5. The index is read first and the metadata are asked afterwards, and an index never gets a text before the metadata know its object, so nothing new is taken for a leftover. The unit logs how much it was, and `mycelvion.k09.index.strays` counts it. There is no entry in K13: the deletion was proven when it took effect, and what a backup has lost was never deleted by anybody. A comparison that fails is repeated after ten minutes, and a halt ends it.

**A proof without effect.** The proof of a deletion comes before its effect. When a unit ends in between, the entry stands alone, and the next deletion gets the same number. An entry therefore counts as in effect only if no later one has its number or its object. The others are carried out at the next start as new deletions, with a number and a proof of their own. A deletion that a source has reported is left out if the source has confirmed the item since: it has the item again.

**What can still be cited.** An event can be lost, and a restored holder has old data. So `POST /v1/references` tells a holder about up to 1,000 objects and statements at a time what became of each: `in_force`, `ended` (a statement that was rejected or replaced, or that has lost a source), `deleted`, or `unknown`. After a restore K09 may not know something that came after the backup; that is `unknown`, never `in_force`. The answer names every ID that was asked about, and has nothing else in it. The caller has only its certificate, like for the deletion log.

**Erasure for K17.** No decision leads here yet, because K09 names no objects that could be chosen (3.7). `POST /v1/erasures` takes up to 500 objects and erases all of them or none. K17 has decided and is the only caller, so K03 is not asked again; the evidence names the person of the token. The order has the reference of the entry with the decision (`k17.request`), and every `w.deletion` names it (`decision`), also one that a replay proves anew. K09 cannot read an entry of K17, so it does not check the reference; an auditor can. An object that was deleted before is answered with its deletion, one that K09 never held as unknown. An object of another area than that of the token refuses the whole request: K17 counts an unknown object as erased, so K09 must not call one unknown that is there.

**Whose data an erasure takes.** Only K17 knows the legal holds, and only K09 knows to whom an object belongs. So K17 asks `POST /v1/erasures/affected` before it decides. For each object that is there the answer has the pseudonyms of its owner (3.7) and of the authors, owners and reviewers of the statements that rest on it and still have their text, because that text goes too. Whoever may only read the object is not among them, and neither is an earlier owner. Objects that are gone, or that K09 never held, stand apart, so nothing is left out in silence. Objects of another area refuse the question as they refuse the erasure.

**Erased content does not come back.** The source may still hold an object that was erased here, and its connector delivers it again with the next full sync. K09 keeps the hash of the item's name in the source and of its content, and refuses the same content (`k09.conflict.erased`); a changed one, e.g. without the personal data, is a new object.

### 3.5 Availability, directory and rooms (ADR-0022)

Scheduling needs facts, not content. Free/busy and address book reads may cover people of other areas of the installation (ADR-0024); rooms and everything else stay in the caller's area. `k09.availability.v1` offers three live operations on Microsoft Graph, served by the retrieval service and the Graph connector worker; nothing is indexed.

| Operation | Graph | K03 resource | Credential |
|---|---|---|---|
| Free/busy slots of people and rooms | `calendar/getSchedule` | `Target` kind `calendar.free-busy` (others), `calendar` with owner = principal (own) | Interactive: On-Behalf-Of. Scheduled: application permission narrowed by Exchange RBAC for Applications (`Calendars.ReadBasic`), as in 3.3 |
| Address book lookup | `users`, `me/people` | `Target` kind `directory` | On-Behalf-Of; scheduled: `User.ReadBasic.All` |
| Rooms | `places/microsoft.graph.room` | `Target` kind `places` | On-Behalf-Of; scheduled: `Place.Read.All` |
| Absences (ADR-0026) | HR system through a `row_owner` source, or approved out-of-office in the calendar | `Target` kind `absence` (own, or direct reports' through `default.team.absence-read`) | Source credential of the connector |

Absence results contain only date ranges and the state `absent`, never the type or reason. Results contain only times, ids, display names, addresses and fixed enums: never the subject, body, location text or attendees of an event. They carry `trust: internal` and data class `internal`, so they do not switch on `untrusted_input` or `sensitive_data` in an agent session (K06 LLD 4). Each call is decided by K03 and evidenced like a retrieval (`f.retrieval.evidence`, operation name instead of query hash). Booking a room is a `calendar.write` on the own calendar with the room's address as attendee; whether the room accepts is the room mailbox's booking policy in Exchange.


### 3.6 Contact on file for one-time codes (ADR-0027)

For the E1 level of an external requester, K01 asks K09 for the contact on file of a customer reference (`POST /v1/contact-lookup` on the CRM or ERP source of the "public front" area). K09 returns only a delivery handle (masked address and a channel id), never the address itself to the agent; `k01-front` redeems the handle once (`POST /v1/contact-lookup/redeem`, its K22 certificate only, within 10 minutes) and gets the address for one code message through a K20 translator (ADR-0030). Lookups and redemptions are not indexed, not logged with the address, and limited per conversation and reference.

The lookup also returns a keyed hash of the contact; K01 revokes platform credential bindings of the reference when it changes. Where the operator keeps credential bindings in the CRM (ADR-0031), `k01-front` reads them with `POST /v1/credential-lookup`: public keys, expiry and the customer's domain only, the same empty answer for unknown references, offered only while `front.verify-passkey` or `front.verify-agent-key` is on.

The contact lookup and its redemption are offered while `front.contact-verification` or `front.verify-magic-link` is on in the area (either method needs the contact on file); when both are off K09 answers `k09.forbidden.feature_off` (K18 LLD part 2, ADR-0028, G-49).

### 3.7 Requests of people (K17 LLD 3)

K09 is a holder of personal data, and `k09-retrieval` answers for both units. It does what every holder does (K17 LLD 3.2); here is what only K09 knows.

**What belongs to a person** is every object whose source names them as its owner, in every area. As long as rights are stale (3.2), it is the owner before. Whoever may only read an object does not own it. An item of a `mapped` source has no owner, so nothing there belongs to anybody. K09 also has the statements that the person has written, answers for or has reviewed last.

| Request | What K09 does |
|---|---|
| Access | It confirms that there is something, and K17 fetches it with `exportRecords`: of an object its source, title, link, format, size and time, not the content, which the person has in the source; of a statement what the person has to do with it, its text for the author, and the justification for the reviewer |
| Erasure | The objects are deleted as in 3.4 with the reason `erasure`, at most 100 in one transaction, until none is left. The confirmation names up to 50 of the entries `w.deletion`, the last one among them; every entry names the request. Statements that rest on an erased object end and lose their text. The other ones stay: they say something about the knowledge of the area, and once K02 has erased the person, the pseudonym leads to nobody |
| Rectification, objection | Left to the controller with a note: what K09 has comes from the sources and changes with them. Earlier revisions stay for citations (4.3) until the object is deleted, and the note says so |

**What K09 cannot look for.** Objects of others can mention the person. K09 knows only the pseudonym, and texts have names. Every answer says so in a fixed note, and an erasure therefore always ends as `partial`, also when nothing belonged to the person: the data protection officer decides about it (K17 LLD 3.3).

**What the data protection officer does.** K09 names no object in its confirmation, and K17 has only those erased that the holder has named. So nobody can have a single object of somebody else erased through a data request yet. Until then:

1. Whoever may read the documents looks for the person there, e.g. with a question in K01. Pictures, scans and what the search cannot read have to be looked for in the source.
2. The document is deleted in its source. K09 learns it from the connector and deletes the object for everybody, with all its revisions and everything derived from it (3.4). A version without the personal data can come back as a new item. Correcting the document in its place is not enough: K09 keeps the earlier revisions for citations.
3. The officer settles the part of K09 in K17 without naming an object, and writes into the justification what was done.

During a halt, and as long as deletions are missing after a restore, a request waits.

---

## 4. F4: Retrieval

### 4.1 Flow

```mermaid
sequenceDiagram
  participant K05 as K05 assistant
  participant R as K09 retrieval
  participant I as Indices
  participant C as Connector (live)
  participant K03 as K03
  participant K13 as K13
  K05->>R: POST /v1/retrievals (query, purpose, token aud k09)
  R->>R: fix snapshot (index generation, rights versions, deletion watermark)
  par index
    R->>I: hybrid search (BM25 + vectors), area partition, sources in reach
  and live
    R->>C: live search with exchanged token or OBO assertion
  end
  R->>R: merge (reciprocal rank fusion), optional rerank via K10
  R->>K03: DecideBatch(read, hits with indexed attributes)
  R->>R: drop denied hits silently, re-check deletion log
  R->>K13: f.retrieval.evidence per released hit
  R-->>K05: evidence (passages, anchors, sources, status), completeness
```

1. **Snapshot:** the request fixes index generation, rights versions and deletion watermark. Every later step uses only this snapshot (Mnemosarch `QueryEpoch`): one transaction on the metadata resolves all hits of the indexes to objects, current revisions and rights, or to statements, and a hit that it does not know, or knows only as an old revision, is dropped.
2. **Search:** BM25 and vector search in the area's partitions, limited to the sources and the statements of the knowledge spaces in reach of the question. Each returns up to 200 passages, whatever `top_k` is, because K03 can deny any of them. There is no pre-filter by the groups of the person: their token does not name them, and only K03 decides with them (step 4). K09 asks both indexes at the same time and embeds the question on behalf of its person with the model of the generation; if it cannot, words alone are searched (`mode=fulltext`). The two lists become one by the places a passage has in them (reciprocal rank fusion with the constant 60), because scores of two indexes cannot be compared.
3. **Live search** for sources in `live_only` or `taken_over` with live enabled, in parallel, with a deadline (default 2 s). For On-Behalf-Of (interactive runs only), K09 obtains the user assertion from K02 (`/v1/user-assertions`, with an agent for its plan step) and the connector performs OBO; for scheduled runs it uses the narrowed application permission on the signer's own resources; for MCP and REST it exchanges the token (K02 LLD 5.4). If the person's session has ended, the live source counts as not answered (`partial`).
4. **Decision and freshness:** K03 `DecideBatch` with action `read` over all hits; each item carries area, data class, source, and the readers and reader persons of the snapshot's rights version. Then each allowed index hit from a `taken_over` source whose rights are stale, older than its data class allows, or whose data class requires a live check, is checked through the connector's `liveCheck` in the person's context within the deadline; items the source does not confirm are dropped (3.2, ADR-0035). For a stale item K03 is asked with the readers it had before the revocation was reported: the live check can only take a right away, never give one. A hit that K03 denies never reaches the source, which saves calls and keeps the time of the answer free of hints. Live hits carry the source's own check as `source` and are still decided by K03 for area, purpose and data class.
5. **Release:** denied hits are dropped without trace in the response; the deletion log is checked once more, and so are the statements: one that has ended since the snapshot is dropped, and one that a second person has raised leaves with its new status; `f.retrieval.evidence` (version 2, with `rights_check` and, for index rights, `rights_age_s`) is written per released hit; then the response is returned.

**What a token reaches.** A token with the scope `read:knowledge` reaches all sources of its area; with `read:space/<id>` it reaches only those of the knowledge spaces it names, and the statements of these spaces. K09 checks this itself for a person, because K03 looks at the scope only when an agent acts. A question for a space outside of the scope is refused as `forbidden.denied`; without such a question, sources out of reach look as if they did not exist. A stopped source is out of reach for everybody (2.4).

**What the decision is asked with.** An item is a `Document` with the ID of the object; several passages of one object are one item. If its source belongs to a knowledge space, K03 learns that too, because a delegation can be limited to a space (K03 LLD 3.2). A statement is a `Document` of its own (2.2); the statements that it has a relation to are decided as well, and what K03 denies is missing among its relations. For a hit of the live search the item names the person as its only reader: the source has decided about reading, K03 decides about area, purpose, data class and agent rules.

**Nothing found and nothing allowed look the same.** The response then has no policy version, because K03 is only asked when there are hits. The time does not tell them apart either: a response without evidence leaves at the next full half second after the request came in, so the time of a decision does not show.

### 4.2 Result

Each hit is **evidence**: passage text, anchor (object, revision, range), source, title, data class, rights version, time of the last change, and the evidence reference. A statement is evidence of its own: its anchor names the statement, its source standard is `statement`, and it carries status, origin, validity, relations and who has reviewed it when, so that K05 can weigh it against others. The justification of the review is not evidence; `Statement` has it. A statement by a person has `trust: internal`; a generated one is only as trustworthy as the least trusted of its sources, and `external` once one of them is deleted, because nobody knows any more who could write there.

A question finds statements in force, with `min_status` only from that status on, and with `statements_only` nothing else. A statement whose validity has not begun is not found. One whose validity has ended is found and names the end: whether it still helps depends on the question, and only K05 sees the other evidence. The response carries one **completeness** value only:

| Value | Meaning |
|---|---|
| `complete` | All configured sources answered within the deadline |
| `partial` | At least one source did not answer (named by source type only, never with counts) |
| `unavailable` | No source answered |

The value follows from the sources in reach of the question, never from hits. A source did not answer if an index that holds it did not answer in time, if its first full sync is not complete, if its connector never reported or has been silent for longer than its rights may age, or if it should have been asked live and said nothing. The statements in reach count as one more source of the type `statement`, which did not answer if the full-text index did not. A question that reaches neither is answered `complete`. The value does not speak about single items whose text still waits or cannot be read (3.1).

Only the full-text index has every passage. If it alone does not answer, the vectors still find something: the answer says `mode=vector` and is `partial`, with every source that is indexed among those that are missing. If only the vectors are missing, or the model for the question, every source has answered: `complete` with `mode=fulltext`.

No counts of total hits, denied hits or hidden documents are returned (Mnemosarch pattern). `mode` says how the index was searched: `hybrid`, `fulltext` only by words, `vector` only by vectors.

### 4.3 Citation

`GET /v1/passages/{id}` returns a passage again under the same checks, for citations shown later. K03 is asked with a batch of one item, so that the evidence names the decision as it does for a question. A passage of an earlier revision comes with the title and link of that revision, opened from its sealed description. A passage that the metadata know but the index has lost, or has with another text, is an error of K09 (`internal.bad_response`), not a missing passage. A statement is cited by its own ID. It comes with the status it has now, also when it has been rejected or replaced since, so that whoever cites it can see that; its text is the sealed one, because the indexes lose a statement with its end. An erased one does not exist any more. `GET /v1/objects/{id}/revisions/{n}/content` returns the original only under the purposes `answer-question`, `act-on-behalf` and `audit`, after the same checks, and is evidenced. An object the person may not read and one that does not exist look the same (404, at the next full half second).

---

## 5. Agents and MCP

Agents (K06) use the same API with a **step token** (audience `k09`, `act` = agent, `del` = delegation, `stp` = plan step). K09 consumes the token's `jti` once in its replicated store, checks that the request matches the step's target, and writes `t.step` with result and duration (ADR-0020). A token that was used before or belongs to another step is refused, and K21 hears of it (`k09.step.refused`, K02 LLD part 2, 4). The scope must contain `read:knowledge` or a narrower `read:space/<id>`. Under an assistant step K05 calls with **derived** step tokens (`stp.drv`, K05 as outer actor): K09 consumes each once, checks that the step's crossing is `k05`, and writes no `t.step` for them (K02 LLD part 2, 4.1). K01 offers retrieval as an MCP tool (`search`, `cite`) to people's own clients; K09 itself does not speak MCP towards agents.

---

## 6. Mnemosarch against standard systems

| Need | Mnemosarch (analysis 4.5) | Standard systems (chosen) |
|---|---|---|
| Originals and revisions | Good, encrypted, content-addressed | S3 API + PostgreSQL; same pattern |
| Full text with anchors | Good for text, Markdown, mail; limited PDF, HTML, DOCX, no OCR | OpenSearch + Tika + Tesseract |
| Vectors | Not yet | Qdrant |
| Statements with status | Partial; no `proven`, no promotion | PostgreSQL, status model from HLD |
| Live retrieval | No | Connector workers |
| High availability | No, single node | All components HA |
| Deletion with provenance | Good | Same pattern, own implementation |

**Result:** stage 1 uses standard systems and adopts Mnemosarch's patterns (snapshot, last-barrier check, anchors, provenance and invalidation, three completeness values). An adapter `originals.mnemosarch` may be offered once Mnemosarch has replication; it must pass the same contract tests.

---

## 7. Operations

| Item | Value |
|---|---|
| Deployments | `k09-retrieval` (≥ 3), `k09-ingest` (≥ 2, with the derivation workers, scaled by queue length), one `k09-connector-<name>` per source |
| Latency target | Retrieval p95 ≤ 800 ms with index only, ≤ 2.5 s with live sources; K03 batch included |
| Ingest | ≥ 50 documents/s per ingest instance; derivation by queue |
| Partitions | OpenSearch index and Qdrant collection per area and generation; the metadata says which generation of an area is in use, so re-indexing switches both at once |
| Re-index | From originals at any time (I-08); new extraction or embedding version → new generation, old one kept until switch |
| Backup | PostgreSQL and originals by Velero/CloudNativePG (K18 LLD); indices are rebuilt, not backed up (optional snapshots for faster restore) |

---

## 8. Failure cases

| Failure | Behaviour |
|---|---|
| K03 unreachable | Retrieval halts (503), never releases unchecked hits |
| K13 unreachable | Ingest and retrieval halt (I-03) |
| K10 unreachable, or no model may be used | Retrieval searches by words only, reported in the response as `mode=fulltext`; embedding jobs wait, those that were refused until the models change (3.1) |
| Qdrant unreachable | As with K10 |
| OpenSearch unreachable | Search by vectors only, reported as `mode=vector` and `partial` (4.2); without vectors `unavailable`. A single passage answers `k09.unavailable.provider` |
| Live source slow | Deadline, then `partial` |
| Connector stops | Rights freshness ensures stale objects drop out after the maximum rights age |
| Graph throttling | Back-off; sync lag reported to K15 |
| K18 unreachable | Ingest and derivation halt (`k09.halted.keys`); retrieval goes on, only originals and statements in the database cannot be opened |
| K02 unreachable | Ingest of items whose rights name people halts; retrieval halts, because no token for K03 can be had |
| Originals store unreachable | Ingest of new content answers `k09.unavailable.provider`; derivation and removal wait (3.1) |
| Tika unreachable, or OpenSearch for the workers | Ingest goes on; derivation waits (3.1). What was delivered meanwhile is found once the work is done |
| The evidence chain has a deletion that neither unit has written | `k09.halted.deletions`, and nothing is deleted. It does not end by itself (K13 LLD 7) |
| Database restored | `k09.halted.deletions` until the replay is done (3.4); after a loss in the chain that can last until people have released the halt. If numbers stay missing, K13 has lost entries as well: restore a later backup, or start with an empty database and let the connectors deliver everything again |

Own errors ([`k09-errors.yaml`](../../../contracts/k09-errors.yaml)): `invalid.label`, `invalid.data_class`, `invalid.source`, `forbidden.source`, `forbidden.feature_off`, `conflict.source_state`, `conflict.second_person`, `conflict.statement_state`, `conflict.erased`, `halted.deletions`. The others are the shared reasons. A source that did not answer is no error but `partial` (4.2).

---

## 9. Security

- Source credentials only in the connector workers (K18 secrets, per source), never in the retrieval service.
- Originals encrypted at rest with a data key per revision; crypto-shredding on deletion (3.4).
- The store for originals demands signed requests (AWS Signature Version 4, HMAC-SHA-256 with the access key of the bucket). That key only opens the bucket: it reads nothing, because everything in it is sealed, and it replaces no check between components. For the store that Mycelvion brings along the key is public, because the companion decides by the certificate who gets in; an S3 service of the operator has a key of its own. The connection to the companion of the store is the post-quantum TLS of the installation.
- Area partitions in every store; queries never span areas (I-15).
- Callers per operation (`x-mycelvion-consumers`): administration only through K01, erasure only from K17, deletions only for K05, K12 and K17, contact and credentials only for `k01-front`. Connectors reach only `k09.ingest.v1`.
- The indexes hold the text of passages, because no search works without it. They are trusted for finding, never for deciding: rights, revision and deletion come from the metadata, and a passage is released only if the hash of its text and path and that of its title and link are the ones stored there.
- Tika gets the content of originals in the clear and keeps nothing of it. A document from outside can be hostile, so each is read in a process of its own with limits for time, memory and size, and the program reaches nothing but its companion.
- No content in logs or metrics; queries are stored only as hashes in evidence.
- Prompt injection from content is out of scope for K09 but every passage carries its origin so that K05/K06 can treat it as untrusted (I-07). Trust follows who can write, not where content is stored (ADR-0037):
  - Each source declares `writers`: `curated` (a named group of editors), `organisation` (any account of the customer) or `external` (people outside can write: mail, ticket portals, forms, guest or anonymous sharing). Default `external`.
  - The source's `trust` is derived: `internal` only for `curated` or `organisation`. A configuration asking for `internal` with `external` writers is refused. Mailboxes (`imap`, Graph mail and calendar item content) and containers for which the connector reports guest or anonymous sharing at a sync are `external` regardless.
  - Per item, the connector reports `external_author` (sender from another domain, guest account, portal user). Such a passage is returned with `trust: external` even from an `internal` source. If the connector cannot tell, K09 treats the item as external unless the source is `curated`.
  - K06 counts every passage with `trust: external` as untrusted input. Content written by the organisation's own accounts stays `internal`; an insider who plants instructions is covered by the untrusted `context` channel of K10, the user's own rights (I-16) and the token and guardian checks (I-17).

---

## 10. Tests

| Level | Content |
|---|---|
| Unit | Snapshot, rank fusion, rights freshness per data class, stale rights, completeness values |
| Derivation | Text, HTML, Word, PDF and mail with attachments through a real Tika; what a passage covers; each step that fails with its reaction (3.1); programs that are away and come back |
| Revocation | Remove a reader in the source; expected: after the notification the item is no longer released from the index; `restricted` and stale items without a live answer are dropped; the response reveals nothing about dropped hits (ADR-0035) |
| Contract | The three OpenAPI contracts and the events against the implementation; every connector against `k09.connector.v1` |
| Rights | Per standard: a document visible to group A is never released to a person outside A (pre-filter disabled, K03 only); sharing links; changed rights after delta |
| Deletion | Delete original → gone from retrieval at once, derivatives invalid, statement invalid, K12 event; replay after restore; what can still be cited of objects and statements in every state |
| Statements | Who writes, reads and reviews; what counts as not found; one takes the place of another; a source with a higher class than the space; the end with a source, with and without the text; which of them a question finds, and one that ends or is reviewed during the decision; the list with full pages whatever is denied, its order, and one that ends meanwhile |
| Platform | In the stand (`stand check path`): a file becomes a passage that a person finds, a statement on it is found by those who may read it, and by nobody after its rejection |
| Leakage | No counts, no timing difference beyond tolerance between "no hits" and "hits denied" |
| Load | Latency targets with 10 million passages per area |
| Graph | Test tenant; throttling simulation |

---

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L09-1 | Graph store for relations beyond statements | Stage 1: relations in PostgreSQL; evaluate a dedicated graph store when queries need traversal |
| L09-2 | Google Workspace (Drive, Gmail) as a standard connector | Not in ADR-0003's list; as REST with service account in stage 1 only on demand (see L02-5) |
| L09-3 | Embedding model per data class | K10 chooses one model per generation, for content without a label (3.1). Whether an area needs a second one for a higher class is open; until then such objects are found by their words |
| L09-4 | Rights for OData and REST sources beyond `mapped` | Per customer source in the connector configuration |
| L09-5 | Originals store at site A (Azure) | S3-compatible gateway or Blob adapter; check in the K18 deployment design |
| L09-6 | A hit of a live search (4.1, step 3) that K09 has never ingested has no object in its database, so `POST /v1/references` (3.4) would call it `unknown`, and K05 would hold back every claim about it for good | To be solved before a connector with live search is built. K09 has to know what it has released from there under which ID, without its content, or say in the answer that the question does not apply to it |

---

## 12. Deviations

Where the code knowingly differs from this design (guideline 4).

| Design | Code | Why |
|---|---|---|
| `rights_mode: row_owner` (3.2) | Setting up such a source answers `k09.unavailable.not_built` | K02 has no way from the value of an IdP attribute to a person; taken as it is, the item would have no owner |
| Originals belong to a revision (2.1) | When the unit ends between storing an original and committing its revision, the sealed original stays in the store. Nothing looks for such leftovers | Its key is nowhere, so nobody can open it; it costs space |
| Rerank (4.1) | The order is that of the rank fusion | It costs a call of a model per question. Whether it helps needs a measurement with real questions |
| Threshold for vectors (4.1) | A question by meaning always finds something, however far away it is | What is near enough depends on the model; no contract has a value for it. K05 has to judge the passages |
| Live search and live check (4.1, steps 3 and 4) | No source is asked. One that should have been counts as one that did not answer; an item that needs the confirmation of its source is left out, and `getPassage` and `getOriginal` answer `unavailable.not_built` for it if the source could be asked | The connectors come later |
| Questions of agents (4.1, 5) and statements that they write (2.2) | `k09.unavailable.not_built` | The step of a task plan has to be consumed first, which comes with the agents of stage 2 |
| Objects of others that mention a person are listed for the controller (K17 LLD 2 and 3.3) | K09 does not look for them, and says so in every answer (3.7) | No contract tells K09 what to look for: names are only in K02, which has erased them when K09 is asked. How K09 is to learn it is not decided. What has to be closed before is in K17 LLD, L17-16; K03 also has to be asked about each object then, because the right to decide about requests is no right to delete what belongs to others (3.4) |
| Text in pictures (1) | Tika runs without Tesseract. A scanned document has no text, and nobody finds it by its content | The smaller image of Tika comes without Tesseract, and which languages to read is a decision of the operator |
| A new generation of the indexes (7) | Each area has its first generation. Nothing builds another one yet, not for another embedding model and not after the loss of an index | It needs an operation for administrators, and a count of the work that is left for the old one |
| Administrators work through K01 (2.4, 3.1) | K01 has no operation and no page for sources, knowledge spaces and indexes yet. The operations are there, but no person reaches them | The pages come with K01 |
| Changed title or link (2.1) | Until its passages are renewed, usually a few seconds, nobody finds the item | The title that the index holds is no longer the one of the item, and showing it would be wrong |
| Comparison of the indexes (3.4) | It goes through the generations that the metadata know. After a restore that has lost an area altogether, the indexes of that area stay until the area has content again | Nobody can find or get these texts. To look for them, K09 would have to ask both programs for all their indexes |
| Going back to a newer database after a restore (3.4) | The comparison has removed from the indexes what the restored database did not know. The newer one calls those passages current, and no search finds them | The halt stops the comparison until the restore is accepted, and the restore guide says so at the step that releases it. After that only new indexes help, which K09 cannot build yet |
| Erased content does not come back (3.4) | After a restore K09 does not recognise the content of an object that came after the backup and was erased. If its source still has it, it is taken in again | The hashes of its name and content were only in the part of the database that was lost |
| State `degraded` (2.4) | The list of sources shows it, but no event `k09.source.state` announces it | The state follows from the time that has passed, not from a change; what is announced so far are the changes a connector or an administrator causes |
