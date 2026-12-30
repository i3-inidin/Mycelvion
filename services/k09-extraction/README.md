# k09-extraction

## Purpose

Reads the text of originals, e.g. of office documents, PDF files and mails with their attachments ([K09 LLD](../../docs/components/K09-knowledge-layer/lld.md) 1 and 3.1). Used by `k09-ingest`.

This is a program that is not ours: [Apache Tika](https://tika.apache.org/) as a server, licence Apache-2.0. `unit.json` says how it runs, `files/tika-config.json` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k09-extraction`.

## Limits

| Limit | Value |
|---|---|
| Size of a request | 64 MB, as at the companion |
| Texts at a time | 2, each in a process of its own with 768 MB of heap; a third waits up to 30 seconds and is then sent away with 429 |
| Time for a text | 90 seconds, or 60 without progress |
| Characters of a text | 10 million |
| Attachments and other parts | 1,000, nested up to 10 deep |
| Files in `/tmp` for a text | 256 MB |

A text that reaches a limit is kept as far as it was read, and counts as incomplete.

## Not built yet

- Text in pictures. The image has no Tesseract, so a scanned document has no text and nobody finds it by its content.

## Before a new version

1. Read the release notes of Tika for changes to the configuration, to the metadata names that begin with `tk:`, and to the elements of the XHTML (`page`, `slide-content`).
2. Set version and digest in `unit.json` and in `knowledgetest` of [go-knowledge](../../libs/go-knowledge/README.md), and the configuration in both places. The tests of `k09-ingest` then run against the new version.
3. The platform run in CI starts the program as it is described here.

Every derivative names the version of Tika that read its text.

## Security notes

- The program sees the content of originals in the clear. It keeps nothing of it: temporary files are in memory and end with the request, and an error in the log has no text of the document.
- A document from outside is hostile until proven otherwise. Each is read in a process of its own, which is replaced after a crash, a timeout or too much memory, so it can neither stop the program nor see another document for long.
- Only the two endpoints that `k09-ingest` uses are open. The program fetches nothing itself, and its network leads only to its companion.
- `unit.json` does not set `JAVA_TOOL_OPTIONS`: the image has its limits for XML there, and a value of ours would take their place.
- The program runs without root and without privileges, with a file system it cannot write to.
