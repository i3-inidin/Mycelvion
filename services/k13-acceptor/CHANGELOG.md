# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Rules for entries: type and fields from the catalogue, writers per type, principal and actor from the token.
- The chain, the only writer of the log: places, `previous`, repeats, batches that are taken together or not at all, and how log and index come together after a failure.
- The log as files on a volume, written by Tessera, and the index in PostgreSQL.
- `writeEntry` and `writeBatch`, with an entry for every call that is refused.
- `getEntry` and `searchEntries` for the component whose units wrote the entries, within a run or for one type since a time.
- `getBeginning`: when the chain of the installation began, for K17, which names the keys of a person by year.
- Reading with the token of a person whom K03 lets read the evidence of the area (`audit.read`).
- `treeHead`, `inclusionProof` and `consistencyProof`.
- A comparison with the root of the tree for every entry and proof that is answered, and for every round with the tree before it.
- A comparison of the log with the last signed checkpoint after every start, before the first entry is taken.
- The patrol, which compares every entry with the tree and the index although nobody reads it. What it or a reader finds wrong halts the chain until it is right again, also over a restart.
- Later epochs: entries go into the last one. What is left of those before it can still be read, searched, proven and repeated by its key, and is guarded like the last one. The answer to a search names its epoch.
- The beginning of a new epoch when entries are lost and the administrator permits it. Until two people have released a halt of the installation, entries are taken only from the components that they need for that; all others get `k13.halted.epoch`.
- Personal parts: entries that say something about people, encrypted for each person.
- `health`, the heartbeat and the event `k13.halted`.
- The description of the unit (`unit.json`).
- Exact types: only the units that the catalogue names may write entries that somebody acts upon. The first entry of an epoch counts only when `k13` has written it, and only a release by `k14` confirms the epoch, each of this installation.
- A start after a halt of the key for checkpoints: a last checkpoint by a locked key counts when K18 confirms that it has signed it. Without a record in K18, or when K18 does not know the key at all, the chain halts with the new reason `checkpoint_key` instead of `consistency`.
- While a new epoch waits for two people, the readiness report names each checkpoint that K18 does not confirm, so that they know it before they release the halt.
- K13 takes the entries of three releases: what the one before wrote, its own, and what the next one will write (K13 LLD 2.2). Each entry is checked against the version that it names. So the units of an installation can be updated and rolled back one by one.

### Fixed

- The acceptor took a checkpoint by a key newer than those in memory for a contradiction, for up to a minute. Now it reads the keys again first.
