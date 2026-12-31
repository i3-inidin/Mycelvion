# k09-connector-files

## Purpose

Keeps the knowledge layer in step with the files in a directory ([K09 LLD, part 2](../../docs/components/K09-knowledge-layer/lld-connectors.md), [ADR-0044](../../docs/decisions/ADR-0044.md)). The operator gives the directory to the container, e.g. a file share, a synchronised folder or a volume. Every file is an item, and every directory at the top is a container to which an administrator maps the groups that may read it.

It is the simplest source, because it needs no system outside of the installation.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.connector.v1` | 0.6 | provided through [go-connector](../../libs/go-connector/README.md): `startSync`, `health`; nobody can ask this source live |
| `k09.ingest.v1` | 0.8 | called through go-connector |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K13, K14 and `k09-ingest`.

## Test

`go test ./...` in this directory. The tests need no container: the directory is one on the disk, and [go-connector](../../libs/go-connector/README.md) brings the stand-in for K09.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)) and of every connector ([go-connector](../../libs/go-connector/README.md)), and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K09_FILES_DIR` | – | The directory that is the source |

To set up a source, an administrator names this deployment as its connector, with the standard `files`, the rights mode `mapped`, and a mapping from the names of the directories at the top to groups. The entry `*` stands for every directory that is not named and for the files at the top.

## Operations

- **Rights in the file system.** The unit runs as the user 65532, which needs the right to read everything that is to be found. What it may not read counts as gone and is deleted in K09. When nothing arrives although files are there, look at this first.
- **A share that is not connected** looks like an empty directory. The unit therefore takes a directory without any file for a fault: the health notice `source` says so, and K09 keeps what it has. This holds for the whole directory only, so give every share a deployment and a source of its own. For the same reason K09 keeps the last file when somebody deletes it.
- **Trust.** The unit cannot tell who wrote a file. Passages from it count as external, unless the administrator says that only a named group of editors writes into the directory (`writers: curated`).
- **What is left out.** Names that begin with a dot or with `~$` (locks of Office), links, and everything that is neither a file nor a directory. A path above 512 characters is counted as left out.
- **Changes.** The unit goes through all names every time, 15 minutes after the last time, and reads only files whose size, time or directory entry has changed. After a share was copied to another place it reads all of them once; K09 recognises the same content.
- A file that somebody writes just now is left out until the next time.

## Security notes

- The unit never writes into the directory. Mount it read only.
- Links are not followed, not even within the directory: whoever may write into a directory that many can read could otherwise show them a file from one that few can read. The same holds when a link takes the place of a file after the unit has seen it.
- The rights in the file system do not decide who finds a file, only the mapping does. A file moved to another directory at the top has other readers after the next sync.
- The log has only hashes of paths.
