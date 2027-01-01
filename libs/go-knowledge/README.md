# go-knowledge

## Purpose

What the units of the knowledge layer share ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 1.1 and 2), so that both mean the same by every row and every index field. Owner: K09. Consumers: `k09-ingest`, `k09-retrieval`. No other component uses it or reaches the stores behind it.

| Package | What it does |
|---|---|
| `knowledge` | Model and rules: sources, knowledge spaces, items with revisions and readers, passages, statements, questions, derivatives, work that waits, data class, age of rights, trust. No access to any store |
| `records` | The metadata in PostgreSQL: schema, transactions, queries |
| `journal` | Events of a change, sent after it through the outbox |
| `deletion` | The one way to delete objects: next numbers, proof, effect, events, and the end of the statements that rest on them. At the start of a unit the replay of what its database has lost |
| `statement` | The one way to change statements: proof, effect with the work for the indexes, event |
| `originals` | Originals in an S3-compatible store, sealed with a data key per revision |
| `fulltext` | Passages and statements in OpenSearch, one index per area and generation: put, find by words, hide, remove |
| `vectors` | The same with their vectors in Qdrant, one collection per area and generation: put, find by meaning, remove |
| `embedding` | Vectors of texts from the model gateway K10 |
| `document` | The form in which both indexes keep a passage |
| `program` | Requests to the programs that are not ours, behind their companions, and a watch over them |
| `knowledgetest` | These programs in containers, a stand-in for K10, and a component that hears the events of K09; for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.retrieval.v1` | 0.21 | names of sources, knowledge spaces and relations of statements in JSON, what can still be cited, and work that was given up |
| `k09.ingest.v1` | 0.8 | names of the sync state in JSON |
| `k09.events.v1` | 0.3 | events, checked against the contract of the unit |
| `k13.event-types.v1` | 0.71 | evidence types `w.deletion` and `k09.statement` |
| `k03.catalogues.v1` | 0.18 | data classes, ages of rights, sensitivity labels |
| `k18.key-service.v1` | 0.6 | data keys under the purpose `k09.data` |
| `k10.model.v1` | 0.7 | vectors of texts (`embed`) |
| S3 API with AWS Signature Version 4 | – | the store for originals; only `PUT`, `GET`, `HEAD` and `DELETE` |

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-knowledge`. The tests need Docker: those of `records` start the PostgreSQL image pinned in [go-store](../go-store/README.md), those of `originals`, `fulltext` and `vectors` the programs pinned in `knowledgetest`, with the settings from their directories in [`services/`](../../services/). K10 is a stand-in whose only model knows words; the same text always has the same vector.

## Configuration

Settings of the database as in [go-store](../go-store/README.md), with the prefix `MYCELVION_K09_`. Both units of K09 use the same database and the same store for originals:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_K09_ORIGINALS_ADDRESS` | – | Address of the store's companion. Without it the unit starts, but keeps and reads no original |
| `MYCELVION_K09_ORIGINALS_BUCKET` | `originals` | Bucket; it must exist |
| `MYCELVION_K09_ORIGINALS_REGION` | `garage` | Region the store expects in signatures |
| `MYCELVION_K09_ORIGINALS_ACCESS_ID` | – | Name of the access key for an S3 service of the operator. Without it the unit uses the key of [k09-originals](../../services/k09-originals/README.md), which is public |
| `MYCELVION_K09_ORIGINALS_ACCESS_FILE` | – | File with this access key; needed when a name is set |
| `MYCELVION_K09_K09_SEARCH_ADDRESS` | – | Address of the companion of the full-text index. Without it the unit starts, but nothing is put into the index or found in it |
| `MYCELVION_K09_K09_VECTORS_ADDRESS` | – | The same for the index of vectors |

## Operations

- Both units bring the schema to their version at the start; one of them does it, the other waits. During an update the older unit keeps running, so a step of the schema never breaks the version before it.
- Health notice `events of changes`: events wait because the event transport does not take them. Either unit sends those of both.
- Health notice `k09-originals`: the store for originals does not answer, or it refuses the access key.
- Health notices `k09-search` and `k09-vectors`: the index does not answer.

## Security notes

- `records` writes no evidence. A unit writes the entry to K13 before the change applies (I-03) and saves its reference with the change.
- Titles, links and texts of items are never in the metadata in the clear, nor are the texts of statements and the justifications of their reviews.
- A deletion takes the name, the readers and the wrapped keys of an item with it in the same transaction. What stays are hashes, by which content that was erased is recognised. Unless the source itself has deleted the item, the texts of the statements that rest on it are gone as well.
- The store for originals gets only sealed content under names that say nothing. Every revision has a data key of its own under `k09.data`; once its wrapped form is deleted, no copy of the original can be opened.
- Signatures for the store are HMAC-SHA-256, as its protocol demands. They give access to the bucket and protect nothing else. The access key of the store that Mycelvion brings along is in the code: its companion decides who gets in, not the key.
- Both indexes hold texts and titles in the clear, because no search works without them. What they return is only a hint: a unit releases a passage only after it has compared its hashes with the metadata and K03 has decided.
- Errors of the database and of the programs reach the log, never a caller. Of an error of an index only its kind or its status does, because its text can have content in it.
