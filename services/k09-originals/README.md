# k09-originals

## Purpose

Keeps the originals of the knowledge layer: every revision of every item, sealed before it comes here ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 2.1 and 3.1). Used by `k09-ingest` and `k09-retrieval`.

This is a program that is not ours: [Garage](https://garagehq.deuxfleurs.fr/), an object store with the S3 API, licence AGPL-3.0. `unit.json` says how it runs, `files/garage.toml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k09-originals`.

The units of K09 use only `PUT`, `GET`, `HEAD` and `DELETE` of the S3 API. An operator can therefore use another S3-compatible store: then this directory is not deployed, and the access key of that store is in the settings of [go-knowledge](../../libs/go-knowledge/README.md).

## The access key

S3 knows no request without a signature, so the store needs an access key. The one in `unit.json` is public and protects nothing: only the companion reaches the store, and it lets in only the certificates of the units that use it. Whoever got past it would find sealed content under names that say nothing.

## Not built yet

- More than one node. The store runs as one, and what it keeps is as safe as its volume.

## Before a new version

1. Read the release notes of Garage for changes to `--single-node`, `--default-bucket`, their environment variables, and the format of the metadata.
2. Set version and digest in `unit.json` and in `knowledgetest` of [go-knowledge](../../libs/go-knowledge/README.md), whose tests then run against the new version.
3. Name the lock file of its source in [`sources.toml`](../../tools/supply-chain/sources.toml). The program does not say what it is made of, so the scan in CI reads this file instead.
4. The platform run in CI starts the store as it is described here.

## Security notes

- The store knows neither content nor names of items, and it has no key. A deleted original that is still in a backup of the store cannot be opened, because its wrapped key is gone.
- The node starts with a file system it cannot write to, except its volume, and without root.
