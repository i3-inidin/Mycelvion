# k09-retrieval

## Purpose

Finds passages, originals and availability; every hit has its own decision. Design: [HLD](../../docs/components/K09-knowledge-layer/hld.md), [LLD](../../docs/components/K09-knowledge-layer/lld.md).

Built so far is the administration of sources and knowledge spaces (LLD 2.3 and 2.4). Every other operation answers `k09.unavailable.not_built`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.retrieval.v1` | 0.12 | provided: `listSources`, `configureSource`, `changeSource`, `listSpaces`, `configureSpace` |
| `k09.availability.v1` | 0.2 | provided |
| `k09.events.v1` | 0.2 | published: `k09.source.state` |
| `k03.decision.v1` | 0.6 | called for the right `knowledge.manage` and for the catalogues, with [go-trust](../../libs/go-trust/README.md) |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, the PostgreSQL database that it shares with `k09-ingest`, and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md).

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K09_`. The database is the same as that of `k09-ingest`.

Sources and knowledge spaces are not settings. A person with the right `knowledge.manage` sets them up through K01.

## Operations

Health as in every unit. One log line per request, without content. The unit is not ready without the database and without the catalogues of K03. The notice `events of changes` in the health report says since when events wait because the event transport does not take them; the change itself is in effect.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K03 decides about every operation. A list has only what the person may set up; a source of another area is answered like one that does not exist.
- A change takes effect only with its entry in the evidence chain (I-03). If the transaction fails after the entry was written, the entry stands for a change without effect.
- `trust` cannot be set: it follows from who can write into the source (ADR-0037), and a wish for another value is refused.
