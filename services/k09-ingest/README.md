# k09-ingest

## Purpose

Takes in what connectors deliver: items with their rights, changed rights, deletions, and how far the synchronisation of a source is. It seals and stores the originals and proves every change before it applies. Its workers then read the texts, put their passages into the full-text index, and take what was deleted out of every store. Design: [HLD](../../docs/components/K09-knowledge-layer/hld.md), [LLD](../../docs/components/K09-knowledge-layer/lld.md) 2.1 and 3.1 to 3.4.

Not built yet: embeddings for the search by meaning, and text in pictures.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.ingest.v1` | 0.7 | provided |
| `k09.events.v1` | 0.2 | published: `k09.original.ingested`, `k09.original.deleted`, `k09.derivative.invalidated`, `k09.source.state` |
| `k02.identity.v1` | 0.19 | called for the pseudonyms of the people in the rights of an item (`resolvePeople`) |
| `k03.decision.v1` | 0.6 | called for the catalogue of data classes and labels |
| `k18.key-service.v1` | 0.6 | called for data keys under `k09.data` |
| `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, K18, the PostgreSQL database that it shares with `k09-retrieval`, the event transport, and three programs that are not ours: the store [k09-originals](../k09-originals/README.md), the reading of texts [k09-extraction](../k09-extraction/README.md) and the index [k09-search](../k09-search/README.md).

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, NATS and the three programs in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md), and a simulated connector delivers.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)), and of the database, the store and the index ([go-knowledge](../../libs/go-knowledge/README.md)), and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_ITEM_MB` | 32 | Largest item in megabytes, 1 to 60 |
| `MYCELVION_K09_ITEMS_AT_A_TIME` | 16 | Requests at a time; with the size of an item they bound the memory of the unit |
| `MYCELVION_K09_BACKLOG` | 10000 | How much work may wait for the search before no new content is taken |
| `MYCELVION_K09_WORKERS` | 2 | Texts at a time, 0 to 32. Each can take up to about 300 MB for a very large item. With 0 the unit only takes in, and other instances do the work |
| `MYCELVION_K09_K09_EXTRACTION_ADDRESS` | – | Address of the companion of the program that reads texts. Without it the work waits |

## Operations

- Health as in every unit. One log line per request, without content. The unit is not ready without the database and without the catalogues of K03.
- Health notice `k09-originals`: the store does not answer. New content is refused as `k09.unavailable.provider`; rights and deletions still arrive.
- Health notices `k09-extraction` and `k09-search`: the program does not answer. Everything is still taken in, and the work waits until the program is back.
- The workers begin when the unit is ready for the first time.
- Log lines `work waits` and `work goes on`: a worker cannot do anything at the moment, because of a halt or because something that it needs is away; the attribute `code` says which.
- Log line `work failed`: an attempt failed and is repeated later. `work given up`: nobody tries again, and the item is not found by this content. The attribute `id` names the object, `code` the reason; `unreadable` means that the original is broken, protected or too large.
- Measurements `work.waiting` and `work.given_up` by kind of work (`derive`, `remove`). Alert when `work.waiting` grows for long, and whenever `work.given_up` is not 0.
- Health notice `events of changes`: events wait because the event transport does not take them; the changes are in effect.
- Log line `an original without an item stays in the store`: a delivery failed, and the store did not remove what it had taken. Nobody can open it, because its key is nowhere.

## Security notes

- A call needs the certificate of a connector. The unit takes only what belongs to the source that names this connector; anything else is refused and recorded.
- Nothing takes effect without its entry in the evidence chain (I-03). If the transaction fails after the entry was written, the entry stands for a change without effect.
- Content, title and link are sealed with a data key of their own before they are stored. They are never in the log. In the clear they go only to the program that reads texts, which keeps nothing, and as passages into the index.
- Whatever a document contains, it is only data: the unit reads headings, paragraphs and tables from it and nothing else. A document that breaks a worker costs one attempt, not the unit.
- People reach the database only as pseudonyms. Somebody K02 does not know becomes no reader.
- Rights that are older than those the unit has change nothing, so a delivery that comes late gives nobody back what was taken away.
