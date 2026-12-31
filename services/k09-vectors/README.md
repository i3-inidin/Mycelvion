# k09-vectors

## Purpose

Finds passages by what they mean: the index of vectors of the knowledge layer, with one collection per area and generation, and one embedding model for each of them ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 1 and 7). Used by `k09-ingest` and `k09-retrieval`.

This is a program that is not ours: [Qdrant](https://qdrant.tech/), licence Apache-2.0. `unit.json` says how it runs, `files/qdrant.yaml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k09-vectors`. What a collection holds is in [go-knowledge](../../libs/go-knowledge/README.md), package `vectors`. The vectors themselves come from the model gateway K10.

## How it starts

The start command names the program itself instead of the script around it, which only looks for damaged collections. The image without root (`unprivileged`) is used. The program keeps its collections in `/qdrant/storage`; everything else it writes goes to `/tmp` and is gone with the container.

## Not built yet

- More than one node, and copies of the collections.
- Building a lost collection anew. The originals have everything that is needed for it, but nothing starts it yet.
- Another model for an area that has one already. It needs a new generation of the indexes (LLD 6).

## Before a new version

1. Read the release notes of Qdrant for changes to its settings and to the interfaces for collections, their indexes, and points (`points`, `points/scroll`, `points/query`, `points/delete`).
2. Set version and digest in `unit.json` and in `knowledgetest` of [go-knowledge](../../libs/go-knowledge/README.md), whose tests then run against the new version.
3. Name the lock file of its source in [`sources.toml`](../../tools/supply-chain/sources.toml). The program does not say what it is made of, so the scan in CI reads this file instead.
4. The platform run in CI starts the index as it is described here.

## Security notes

- A collection holds the text of the passages in the clear beside their vectors, so that a question can be answered while the full-text index is away. Its volume needs the same protection as the originals; a deletion takes everything of an item out of it (LLD 3.4).
- It decides nothing. A hit is released only after K03 has decided about its item, and only if its text is the one whose hash the metadata have.
- The program has no access control of its own switched on: only the companion reaches it, and it lets in only the certificates of the units that use it.
- The program runs without root and without privileges, with a file system it cannot write to. It sends no telemetry to its makers and loads nothing from other places.
