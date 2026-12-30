# k09-ingest

## Purpose

Takes in what connectors deliver: items with their rights, changed rights, deletions, and how far the synchronisation of a source is. It seals and stores the originals, proves every change before it applies, and orders the work for the search. Design: [HLD](../../docs/components/K09-knowledge-layer/hld.md), [LLD](../../docs/components/K09-knowledge-layer/lld.md) 2.1 and 3.1 to 3.4.

Not built yet is the derivation: the work for the search waits in the database, and nothing is found by its content.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.ingest.v1` | 0.7 | provided |
| `k09.events.v1` | 0.2 | published: `k09.original.ingested`, `k09.original.deleted`, `k09.source.state` |
| `k02.identity.v1` | 0.18 | called for the pseudonyms of the people in the rights of an item (`resolvePeople`) |
| `k03.decision.v1` | 0.6 | called for the catalogue of data classes and labels |
| `k18.key-service.v1` | 0.5 | called for data keys under `k09.data` |
| `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, K18, the PostgreSQL database that it shares with `k09-retrieval`, the store [k09-originals](../k09-originals/README.md) and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, Garage and NATS in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md), and a simulated connector delivers.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)), and of the database and the store ([go-knowledge](../../libs/go-knowledge/README.md)), and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_ITEM_MB` | 32 | Largest item in megabytes, 1 to 60 |
| `MYCELVION_K09_ITEMS_AT_A_TIME` | 16 | Requests at a time; with the size of an item they bound the memory of the unit |
| `MYCELVION_K09_BACKLOG` | 10000 | How much work may wait for the search before no new content is taken |

## Operations

- Health as in every unit. One log line per request, without content. The unit is not ready without the database and without the catalogues of K03.
- Health notice `k09-originals`: the store does not answer. New content is refused as `k09.unavailable.provider`; rights and deletions still arrive.
- Health notice `events of changes`: events wait because the event transport does not take them; the changes are in effect.
- Log line `an original without an item stays in the store`: a delivery failed, and the store did not remove what it had taken. Nobody can open it, because its key is nowhere.

## Security notes

- A call needs the certificate of a connector. The unit takes only what belongs to the source that names this connector; anything else is refused and recorded.
- Nothing takes effect without its entry in the evidence chain (I-03). If the transaction fails after the entry was written, the entry stands for a change without effect.
- Content, title and link are sealed with a data key of their own before they leave the unit. They are never in the log.
- People reach the database only as pseudonyms. Somebody K02 does not know becomes no reader.
- Rights that are older than those the unit has change nothing, so a delivery that comes late gives nobody back what was taken away.
