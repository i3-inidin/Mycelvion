# k09-search

## Purpose

Finds passages by their words: the full-text index of the knowledge layer, with one index per area and generation ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 1 and 7). Used by `k09-ingest` and `k09-retrieval`.

This is a program that is not ours: [OpenSearch](https://opensearch.org/), licence Apache-2.0. `unit.json` says how it runs, `files/opensearch.yml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k09-search`. The fields of an index and how it reads German, English and identifiers are in [go-knowledge](../../libs/go-knowledge/README.md), package `fulltext`.

## How it starts

OpenSearch writes into its own configuration directory at the start. Because the program cannot write to its file system, the start command copies the configuration to `/tmp` first, adds `files/opensearch.yml`, and takes out the log file of the memory management, for which there is no place. All other messages go to the output of the container. Everything but the data is gone with the container.

The program cannot load native libraries from `/tmp`, because nothing in there may run. The cryptographic library therefore gets the setting to use only Java (`cpu_variant=java`); without it the start fails. Messages about other native libraries that are missing are normal.

## Not built yet

- More than one node. An index has one shard and gets a copy as soon as there is a second node.
- Building a lost index anew. The originals have everything that is needed for it, but nothing starts it yet.

## Before a new version

1. Read the release notes of OpenSearch for changes to its settings, the analyzers `german` and `english`, and the interfaces `_bulk`, `_search`, `_doc` and `_delete_by_query`.
2. Set version and digest in `unit.json` and in `knowledgetest` of [go-knowledge](../../libs/go-knowledge/README.md), whose tests then run against the new version.
3. The platform run in CI starts the index as it is described here.

## Security notes

- The index holds the text of the passages in the clear, because no search works without it. Its volume needs the same protection as the originals; a deletion takes the text of an item out of it (LLD 3.4).
- It decides nothing. A hit is released only after K03 has decided about its item, and only if its text is the one whose hash the metadata have.
- The security plugin is off: only the companion reaches the program, and it lets in only the certificates of the units that use it.
- The program runs without root and without privileges, with a file system it cannot write to.
