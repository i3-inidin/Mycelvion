# go-knowledge

## Purpose

What the units of the knowledge layer share ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 1.1 and 2), so that both mean the same by every row and every index field. Owner: K09. Consumers: `k09-ingest`, `k09-retrieval`. No other component uses it or reaches the stores behind it.

| Package | What it does |
|---|---|
| `knowledge` | Model and rules: sources, knowledge spaces, data class of an item, age of rights, readers, trust. No access to any store |
| `records` | The metadata in PostgreSQL: schema, transactions, queries |
| `journal` | Events of a change, sent after it through the outbox |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.retrieval.v1` | 0.11 | names of sources and knowledge spaces in JSON |
| `k09.ingest.v1` | 0.6 | names of the sync state in JSON |
| `k09.events.v1` | 0.2 | events, checked against the contract of the unit |
| `k03.catalogues.v1` | 0.9 | data classes, ages of rights, sensitivity labels |

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-knowledge`. The tests of `records` start the PostgreSQL image pinned in [go-store](../go-store/README.md) with Docker.

## Configuration

Settings of the database as in [go-store](../go-store/README.md), with the prefix `MYCELVION_K09_`. Both units of K09 use the same database.

## Operations

- Both units bring the schema to their version at the start; one of them does it, the other waits. During an update the older unit keeps running, so a step of the schema never breaks the version before it.
- Health notice `events of changes`: events wait because the event transport does not take them. Either unit sends those of both.

## Security notes

- `records` writes no evidence. A unit writes the entry to K13 before the change applies (I-03) and saves its reference with the change.
- Titles, links and texts of items are never in the metadata in the clear.
- Errors of the database reach the log, never a caller.
