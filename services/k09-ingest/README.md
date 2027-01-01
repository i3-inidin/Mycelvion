# k09-ingest

## Purpose

Takes in what connectors deliver: items with their rights, changed rights, deletions, and how far the synchronisation of a source is. It seals and stores the originals and proves every change before it applies. Its workers then read the texts, put their passages with their vectors into the two indexes, do the same with the statements that people write through `k09-retrieval`, and take what was deleted or has ended out of every store. Design: [HLD](../../docs/components/K09-knowledge-layer/hld.md), [LLD](../../docs/components/K09-knowledge-layer/lld.md) 2.1 and 3.1 to 3.4.

Not built yet: text in pictures, and a new generation of the indexes.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.ingest.v1` | 0.8 | provided; what connectors do with it is in [part 2 of the LLD](../../docs/components/K09-knowledge-layer/lld-connectors.md) |
| `k09.events.v1` | 0.3 | published: `k09.original.ingested`, `k09.original.deleted`, `k09.derivative.invalidated`, `k09.statement.changed` for statements that end with a deleted item, `k09.source.state` |
| `k02.identity.v1` | 0.22 | called for the pseudonyms of the people in the rights of an item (`resolvePeople`) |
| `k03.decision.v1` | 0.6 | called for the catalogue of data classes and labels |
| `k10.model.v1` | 0.6 | called for the vectors of passages (`embed`), on the unit's own account and under the purpose `ingest` |
| `k18.key-service.v1` | 0.6 | called for data keys under `k09.data` |
| `k10.events.v1` | 0.4 | followed: changes of models, providers and routing rules, after which a model may be allowed that was not |
| `k04.events.v1` | 0.3 | followed: admissions of models, for the same reason |
| `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K10, K13, K14, K18, the PostgreSQL database that it shares with `k09-retrieval`, the event transport, and four programs that are not ours: the store [k09-originals](../k09-originals/README.md), the reading of texts [k09-extraction](../k09-extraction/README.md) and the indexes [k09-search](../k09-search/README.md) and [k09-vectors](../k09-vectors/README.md).

For the vectors K02 needs the workload `k09-ingest` among its `services` with every area that has sources, and K10 an embedding model that the rules of the area name.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, NATS and the four programs in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md), a stand-in for K10 makes vectors of the words of a text, and a simulated connector delivers.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)), and of the database, the store and the indexes ([go-knowledge](../../libs/go-knowledge/README.md)), and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_ITEM_MB` | 32 | Largest item in megabytes, 1 to 60 |
| `MYCELVION_K09_ITEMS_AT_A_TIME` | 16 | Requests at a time; with the size of an item they bound the memory of the unit |
| `MYCELVION_K09_BACKLOG` | 10000 | How much work may wait for the search before no new content is taken |
| `MYCELVION_K09_WORKERS` | 2 | How much work for the search is done at a time, 0 to 32, of each kind: texts, vectors, statements and removals. A text can take up to about 300 MB for a very large item. With 0 the unit only takes in, and other instances do the work |
| `MYCELVION_K09_K10_ADDRESS` | – | Address of the model gateway. Without it the vectors wait |
| `MYCELVION_K09_K09_EXTRACTION_ADDRESS` | – | Address of the companion of the program that reads texts. Without it the work waits |

## Operations

- Health as in every unit. One log line per request, without content. The unit is not ready without the database and without the catalogues of K03.
- Health reason `deletions`: the unit compares its deletions with the evidence chain at every start, and answers `k09.halted.deletions` until none is missing. If it does not end, look at the log line `deletions are not compared`, which has the reason in `code` and `error`. If `error` names K13, it does not answer, or takes nothing from K09 yet because it has begun a new epoch and two people have not released the halt. With `k09.halted.deletions` numbers are missing that the evidence chain has lost as well. Waiting does not help then, and neither does the other unit: restore a later backup of the database, or begin with an empty one and let the connectors deliver everything again (K09 LLD 8). If `error` says `this unit may not write the type`, somebody else has written a deletion: nothing is deleted, and the way on is in the [README of `k13-acceptor`](../k13-acceptor/README.md#operations).
- Health notice `k09-originals`: the store does not answer. New content is refused as `k09.unavailable.provider`; rights and deletions still arrive.
- Health notices `k09-extraction`, `k09-search` and `k09-vectors`: the program does not answer. Everything is still taken in, and the work waits until the program is back.
- The workers begin when the unit is ready for the first time.
- Log lines `work waits` and `work goes on`: a worker cannot do anything at the moment, because of a halt or because something that it needs is away; the attribute `code` says which, and `kind` the kind of work. Work of another kind goes on.
- Log line `vectors are refused`: no embedding model may be used for the data class `data_class` in the area `area`. These items are found by their words only, and `work.refused` counts them. They get their next turn when K10 reports a change of its models, providers or routing rules, and about a minute after K04 has admitted a model. For everything else, such as another policy in K03 or an event that got lost, it takes up to a day.
- Log line `work failed`: an attempt failed and is repeated later. `work given up`: nobody tries again by themselves, and the item is not found by this content. Once the reason is gone, an administrator of the area orders the work again (`repeatWork` of `k09.retrieval.v1`). The attribute `id` names the object or the statement, `code` the reason; `unreadable` means that the original is broken, protected or too large.
- Measurements `work.waiting`, `work.refused` and `work.given_up` by kind of work (`derive`, `embed`, `publish` for statements, `remove`). Alert when `work.waiting` grows for long, and whenever `work.given_up` is not 0. Work under `work.refused` is not late: it waits until a model may be used for it.
- Log line `texts of an index belong to nothing and are removed`, and the measurement `index.strays`: the daily comparison has found texts of items or statements that are not there any more. After an update from a release without the comparison, and after a restore, that is expected once. If it comes again without such a reason, tell INIDIN OÜ: a deletion has left something. `the comparison of the indexes did not end` has the reason in `code`; it is repeated after ten minutes.
- Health notice `events of changes`: events wait because the event transport does not take them; the changes are in effect.
- Log line `an original without an item stays in the store`: a delivery failed, and the store did not remove what it had taken. Nobody can open it, because its key is nowhere.

## Security notes

- A call needs the certificate of a connector. The unit takes only what belongs to the source that names this connector; anything else is refused and recorded.
- Nothing takes effect without its entry in the evidence chain (I-03). If the transaction fails after the entry was written, the entry stands for a change without effect.
- Content, title and link are sealed with a data key of their own before they are stored. They are never in the log. In the clear they go only to the program that reads texts, which keeps nothing, as passages into the two indexes, and to K10, which decides by the data class whether a model may see them.
- Whatever a document contains, it is only data: the unit reads headings, paragraphs and tables from it and nothing else. A document that breaks a worker costs one attempt, not the unit.
- People reach the database only as pseudonyms. Somebody K02 does not know becomes no reader.
- Rights that are older than those the unit has change nothing, so a delivery that comes late gives nobody back what was taken away.
