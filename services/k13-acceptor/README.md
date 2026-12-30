# k13-acceptor

## Purpose

Takes entries into the evidence chain, keeps them in the log and answers for them ([K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 1.1). It is the unit that every other component calls; its certificate carries the name `k13`.

Built so far: the rules for entries, the chain, which is the only writer of the log, and its two stores. The unit cannot be started yet.

| Package | Task |
|---|---|
| `src/domain/entry` | What the log holds: the form of an entry, its canonical bytes and its leaf |
| `src/domain/intake` | Whether an entry is taken: catalogue, writer, principal and actor |
| `src/domain/chain` | Places, `previous`, repeats, confirmation, and what happens after a failure |
| `src/adapters/tree` | The log: entries and Merkle tree as files, written by Tessera |
| `src/adapters/index` | The index in PostgreSQL |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | 0.3 | provided, except for checkpoints and audit packages |
| `k13.event-types.v1` | 0.34 | decides which entries are taken |

## Run locally

Not yet.

## Test

`go test ./...` in this directory. The tests of the index start PostgreSQL in a container and need Docker. The tests of the chain run it over stores in memory that fail before, during and after every step, and restart it at any time.

## Configuration

None yet.

## Operations

How a write goes: the chain collects the submissions that wait, gives their entries places, records them with their content in the index in one transaction, appends them to the log and confirms them. The content stays in the index until the next round, so a round that did not reach the log is finished at the next start. After any failure nobody gets a confirmation until index and log agree again; nothing is buffered.

The volume of the log has one directory for each epoch (`epoch-1`), a file `lock`, by which one process at a time writes the log, and a file `probe`, which is written when nobody else writes. In the directory of an epoch, `tile/` has the entries and hashes in the layout of C2SP `tlog-tiles`, and `.state/` the size of the tree. The file `checkpoint` is a note of Tessera for itself; it has no signature and proves nothing. Back up the volume and the database together; of the two, the volume is the one that cannot be made again.

The chain halts with the reason `log` when a store does not work and goes on by itself as soon as it does. It halts with the reason `consistency` when the stores contradict each other, and stays halted until they no longer do.

## Security notes

- An entry's source is the name in the caller's certificate, its principal and actor are those of the forwarded token. Only K02 and K14 may name people without one.
- Reasons for a refusal name fields, never their values.
- An entry whose content no longer matches its leaf stops the chain as soon as it is read.
