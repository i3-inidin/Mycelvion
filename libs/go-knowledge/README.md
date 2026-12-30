# go-knowledge

## Purpose

What the units of the knowledge layer share ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 1.1 and 2), so that both mean the same by every row and every index field. Owner: K09. Consumers: `k09-ingest`, `k09-retrieval`. No other component uses it or reaches the stores behind it.

| Package | What it does |
|---|---|
| `knowledge` | Model and rules: sources, knowledge spaces, items with revisions and readers, data class, age of rights, trust. No access to any store |
| `records` | The metadata in PostgreSQL: schema, transactions, queries |
| `journal` | Events of a change, sent after it through the outbox |
| `originals` | Originals in an S3-compatible store, sealed with a data key per revision |
| `program` | Requests to the programs that are not ours, behind their companions, and a watch over them |
| `knowledgetest` | These programs in containers, for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.retrieval.v1` | 0.12 | names of sources and knowledge spaces in JSON |
| `k09.ingest.v1` | 0.6 | names of the sync state in JSON |
| `k09.events.v1` | 0.2 | events, checked against the contract of the unit |
| `k03.catalogues.v1` | 0.9 | data classes, ages of rights, sensitivity labels |
| `k18.key-service.v1` | 0.5 | data keys under the purpose `k09.data` |
| S3 API with AWS Signature Version 4 | – | the store for originals; only `PUT`, `GET`, `HEAD` and `DELETE` |

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-knowledge`. The tests need Docker: those of `records` start the PostgreSQL image pinned in [go-store](../go-store/README.md), those of `originals` the store Garage pinned in `knowledgetest`.

## Configuration

Settings of the database as in [go-store](../go-store/README.md), with the prefix `MYCELVION_K09_`. Both units of K09 use the same database and the same store for originals:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_K09_ORIGINALS_ADDRESS` | – | Address of the store's companion. Without it the unit starts, but keeps and reads no original |
| `MYCELVION_K09_ORIGINALS_BUCKET` | `originals` | Bucket; it must exist |
| `MYCELVION_K09_ORIGINALS_REGION` | `garage` | Region the store expects in signatures |
| `MYCELVION_K09_ORIGINALS_ACCESS_ID` | – | Name of the access key that may use the bucket |
| `MYCELVION_K09_ORIGINALS_ACCESS_FILE` | – | File with this access key |

## Operations

- Both units bring the schema to their version at the start; one of them does it, the other waits. During an update the older unit keeps running, so a step of the schema never breaks the version before it.
- Health notice `events of changes`: events wait because the event transport does not take them. Either unit sends those of both.
- Health notice `k09-originals`: the store for originals does not answer, or it refuses the access key.

## Security notes

- `records` writes no evidence. A unit writes the entry to K13 before the change applies (I-03) and saves its reference with the change.
- Titles, links and texts of items are never in the metadata in the clear.
- A deletion takes the name, the readers and the wrapped keys of an item with it in the same transaction. What stays are hashes, by which content that was erased is recognised.
- The store for originals gets only sealed content under names that say nothing. Every revision has a data key of its own under `k09.data`; once its wrapped form is deleted, no copy of the original can be opened.
- Signatures for the store are HMAC-SHA-256, as its protocol demands. They give access to the bucket and protect nothing else.
- Errors of the database and of the programs reach the log, never a caller.
