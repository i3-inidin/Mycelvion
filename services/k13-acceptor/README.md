# k13-acceptor

## Purpose

Takes entries into the evidence chain, keeps them in the log and answers for them ([K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 1.1). It is the unit that every other component calls; its certificate carries the name `k13`.

Built so far: writing entries, also about people, reading them as the component that wrote them or with the right of an auditor, the tree and its proofs, going on in a new epoch after a loss, health and the heartbeat to K14. Every other operation answers `k13.unavailable.not_built`; so does reading what one's own agents did.

| Package | Task |
|---|---|
| `src/domain/entry` | What the log holds: the form of an entry, its canonical bytes and its leaf |
| `src/domain/intake` | Whether an entry is taken: catalogue, writer, principal and actor |
| `src/domain/personal` | What an entry says about people: one encrypted part for each |
| `src/domain/chain` | Places, `previous`, repeats, confirmation, what happens after a failure, reading, the patrol, and new epochs |
| `src/domain/heartbeat` | What K14 hears, and when |
| `src/adapters/tree` | The volume with a log for each epoch: entries and Merkle tree as files, written by Tessera |
| `src/adapters/index` | The indexes of all epochs in PostgreSQL |
| `src/adapters/vault` | Rings and data keys of K18 |
| `src/adapters/signed` | The last checkpoint of `k13-checkpoint`, with its signatures |
| `src/api` | The operations of the contract, and the entries K13 writes about its own refusals |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.evidence.v1` | 0.11 | provided, except for audit packages (`k13-package`) |
| `k13.event-types.v1` | 0.82 | decides which entries are taken |
| `k13.events.v1` | 0.5 | published: `k13.heartbeat` and `k13.halted` |
| `k13.checkpoints.v1` | 0.5 | called once after every start: the last checkpoint |
| `k02.identity.v1` | – | called through [go-trust](../../libs/go-trust/README.md) to check the tokens of people and agents behind an entry |
| `k03.decision.v1` | – | called through go-trust when a person reads: `audit.read` on an `AuditScope` |
| `k18.key-service.v1` | – | called through go-trust for the keys of personal parts (purpose `k13.person`) and the public keys of checkpoints |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, a PostgreSQL database, a volume and, after every start, `k13-checkpoint`: before the first entry it compares its log with the last checkpoint. If there is one, it also needs K18 at that moment, for the public keys of its signatures. From then on it works without both of them; only entries about people need K18. It starts and works without K02 and K03: only calls with a token need the first, and people who read the second (I-23). It also works without the event transport, but then K14 hears nothing and asks for its health.

## Test

`go test ./...` in this directory. The tests of the index and of the whole unit start PostgreSQL and NATS in containers and need Docker. The tests of the chain run it over stores in memory that fail before, during and after every step, and restart it at any time. The tests of the unit write with the library that every component uses, and take the database, the volume, `k13-checkpoint`, K02, K03 and K18 away.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of its database ([go-store](../../libs/go-store/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of the trust kernel ([go-trust](../../libs/go-trust/README.md): `K02_ADDRESS`, `ISSUER`, `K03_ADDRESS`, `K18_ADDRESS`), with the prefix `MYCELVION_K13_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K13_LOG_DIR` | – | Directory of the log, on a volume that belongs to this unit alone |
| `MYCELVION_K13_K13_CHECKPOINT_ADDRESS` | – | Address of `k13-checkpoint` |
| `MYCELVION_K13_NEW_EPOCH` | – | The number of the epoch that may begin when entries are lost. Without it none begins |
| `MYCELVION_K13_NEW_EPOCH_REASON` | – | How they got lost: `backup_restore` or `storage_loss`. The first entry of the epoch says it |
| `MYCELVION_K13_NEW_EPOCH_UNTIL` | – | When the permission ends, for example `2027-01-04T10:00:00Z`; at most 24 hours ahead at the start of the unit |

The last three belong together. In normal operation they are not set (see Operations, after a restore).

## Operations

The unit is ready when its log contains the last checkpoint, index and log agree and both can be written; without entries it tries the writing every 5 seconds. The log line `the log contains the tree of the last checkpoint` says up to which entry the log was compared after the start. One log line for each request, without content. The messages of Tessera have the attribute `origin`.

How a write goes: the chain collects the submissions that wait, gives their entries places, records them with their content in the index in one transaction, appends them to the log and confirms them. The content stays in the index until the next round, so a round that did not reach the log is finished at the next start. After any failure nobody gets a confirmation until index and log agree again; nothing is buffered.

How a read goes: beside the chain, and only up to the last confirmed entry. It goes on while the chain halts, as long as the volume can be read; a search also needs the database. Entries and proofs are compared with the root of the tree before they are answered. An answer is about one epoch and names it; the caller can ask for an earlier one.

The patrol reads the logs of all epochs again and again, 256 entries every 100 ms and a round at most once an hour, and compares every entry with the tree and with its row in the index. After each round there is a log line `every entry is what was confirmed` with the number of entries and the time it took. What it cannot read is a notice with the name `patrol` in the readiness report. It goes no further until that place can be read again.

The volume of the log has one directory for each epoch (`epoch-1`, `epoch-2`), a file `lock`, by which one process at a time writes the log, and a file `probe`, which is written when nobody else writes. In the directory of an epoch, `tile/` has the entries and hashes in the layout of C2SP `tlog-tiles`, and `.state/` the size of the tree. The file `checkpoint` is a note of Tessera for itself; it has no signature and proves nothing. Entries go into the last epoch that has one. Its first entry says what is left of the epoch before it, and only that much of the older directory counts, whatever else lies there. Back up the volume and the database together; of the two, the volume is the one that cannot be made again.

The chain halts with the reason `log` when a store does not work, or when after a start `k13-checkpoint` or K18 do not answer, and goes on by itself as soon as they do. When that takes longer than 5 seconds, K14 hears of it and stops the installation. It halts with the reason `consistency` when the stores contradict each other or the last checkpoint, and stays halted until they no longer do, also over a restart; K14 hears of that at once. With the reason `epoch` it says that a new epoch waits for two people; then it takes entries, but not from everybody. The readiness report names the place. Keep volume and database as they are before you change anything, because they show what has happened. When an entry differs from the tree, only a backup of the volume helps. When only a row of the index differs from its entry, delete it and all rows behind it from the table `entries`: the unit fills them from the log within seconds, but it no longer knows the idempotency keys of these entries.

It halts with the reason `checkpoint_key` when the key of the last checkpoint is locked or unknown and K18 has no record of its signatures. Nobody knows then whether that checkpoint is genuine; what to do is in the [README of k13-checkpoint](../k13-checkpoint/README.md#operations). After a halt of the key `k13.checkpoint` alone this does not happen, and the unit may be started at any time (LLD 4.1).

**An installation keeps its name when it is restored elsewhere.** `INSTALLATION` in the settings of every unit has to be what it was before, on other machines and at another site, too. The name is in every checkpoint and in the source of every entry, and nothing can change it there. This is what somebody sees who restores under another name:

- The acceptor halts with `consistency` and says that the last checkpoint is not valid, and `k13-checkpoint` says `halted` and that a note was changed. Nothing was changed. In a later epoch the acceptor says that the first entry `is by "spiffe://customer-a/k13", and only "spiffe://customer-b/k13" may write it`; the two names show it.
- If the database of `k13-checkpoint` is empty and the log is still in its first epoch, nothing halts, and that is worse: no component finds what it has written, so deletions, switched-off features and destroyed secrets are not repeated. Whoever restores without that database compares the name before the first start.

Stop all units, give them the old name, and start them again. If they have written under the other name meanwhile, restore once more from the backup before that.

**After a restore**, start `k13-checkpoint` with its own database first and do not restore that database together with the log unless it is lost, too: it is what shows that entries are missing. If both come from the same backup, give `k13-checkpoint` the checkpoints that were kept outside of the installation before the acceptor starts ([its README](../k13-checkpoint/README.md#operations)). If nothing is lost, the unit goes on by itself. Otherwise it halts with `consistency`, and the readiness report says that the log has fewer entries than the last checkpoint or than the index. Then this is the way on (LLD 6.1). The order for the whole installation is in [Restore from a backup](../../docs/operations/restore.md):

1. Look for a newer backup of the volume. What the next steps give up stays lost. Never delete checkpoints or rows of the index: they show what is missing.
2. Keep a copy of the volume and of both databases as they are now.
3. Set the three settings of the new epoch and start the unit again. The number is the one in `health` and one more. The log has the warning `a new epoch begins, because entries are lost`, with their number. If none begins, the readiness report says why.
4. Start every unit again whose database was restored, all instances, before the halt is released (K18 LLD 6.2, step 4). It matters most for K05 and both units of K09: they repeat deletions only at a start. One that runs on does not see that its database is an older one, and shows after the release what was deleted.
   - **Do not wait until they are ready.** K09 can become ready only after the release, because it has to write when it repeats a deletion. Until each of them has repeated the deletions that the chain still has, it refuses every call, so nobody gets to see deleted documents or conversations meanwhile. K19 begins a new epoch of its tokens before.
5. Two people release the halt of the installation in K14. If there is none, order one first. Until then only K01, K02, K03, K14, K18, K19 and K22 can write; all others get `k13.halted.epoch`. The readiness report has a notice with the name `epoch`. If somebody else than K14 has written a release, it does not count, and until the epoch is confirmed the notice names the entry and who wrote it; afterwards only the log has it. Afterwards the log has the line `two people have confirmed the epoch, entries are taken from everybody`. Then look whether K09 and K05 become ready. If K09 stays closed with `k09.halted.deletions`, the chain has lost a deletion that K09 needs; it never opens by itself then (K09 LLD 8).
   - **Before that they read the notice `epoch`.** It also names each checkpoint that K18 does not confirm: `K18 has no record of the checkpoint of … entries of epoch …, whose key is locked, so nobody knows whether it is genuine`. Then nothing inside the installation proves that what came back is what was written. Whoever has the locked key and can write into log and register can have changed it. Compare it with checkpoints that were kept outside, or with the last time stamp from before the key can have leaked, and look for a newer backup of K18 first. The two people decide whether to go on without that proof, and the entry `system.checkpoint_key` with `confirmed: false` stays in the evidence chain. If the notice names none while `k13-checkpoint` is `ready`, K18 has confirmed what it was asked, or no key was locked.
6. At once after the release people look at what nobody can see from inside (LLD 6.1). During the halt they cannot, because K03 and K18 refuse it. The observation after the release still stops all actions meanwhile:
   - **Policy sets.** If the database of K03 comes from the same backup, an older version can be in force again, and a rejected one can count as approved. The log of K03 names each version in force from before the loss (`the evidence chain has lost entries, look whether this is still the right version of the area`). The policy administrators of each area check it.
   - **Feature switches and secrets.** K18 repeats by itself what the chain still has, also from before the loss. What the chain has lost, it cannot repeat: if its database comes from the same backup, a feature can be on again or a secret readable that somebody has switched off or destroyed after it. Look at both in K01, and repeat what is missing. Repeat also what was answered with an error shortly before the loss and has had no effect.
   - **Deletions.** If the database of K05 or K09 comes from the same backup as the log, what was deleted after it is there again without a trace: carry out again the requests for erasure that were decided since then.
7. Take the three settings out, and make a backup of all databases and then of the volume at once. A restore to a state from before the new epoch would have no way on (LLD, L13-9).

An entry about people gets its keys before it joins a round, so K18 slows down nobody else. Without K18 such an entry is answered with `k13.halted.keys`, and the chain goes on.

**A unit stops at an entry, and its log says `this unit may not write the type`.** The unit has found an entry that it would act upon, such as a deletion, and somebody else has written it. The message names the number of the entry, its epoch, the source and the hash, for example `entry 4711 of epoch 1, type w.deletion, by "spiffe://customer-a/k09-connector-files", hash sha256:…`. This unit takes no such entry, so either it comes from a release that still took it, or this unit is not what it should be. Treat it as a security incident:

1. Leave the unit closed. It has acted upon nothing. There is no setting that lets it pass the entry, because with one somebody could have a true entry skipped, too. If the unit is `k18-keys`, do not restart the instances that still work: one that starts stays closed for tokens, signatures and rings ([its README](../k18-keys/README.md#operations)).
2. Stop the program that the source names (`k09-connector-files` in the example), and let it enrol for no new certificate. Whoever wrote one such entry can have done more with that name. Its last certificate holds for up to 24 hours: K22 can revoke one, but no unit of the platform asks it to yet.
3. Have an audit package made for the time of the entry and check it with [`k13-verifier`](../k13-verifier/README.md). It lists every entry whose writer may not write it.
4. An entry cannot be taken out of the chain, so the unit does not go on by itself after that. Going on needs a decision about this one entry and a release that knows it, by its hash: the number comes again in another epoch.

**A unit stops at an entry, and its log says that `this release does not know the version` of the type.** The message names the entry as above. A later release of the unit has written it, and this one did not know the version before: somebody has gone back over more than one release, or the release was one for which K13 is updated first (K13 LLD 2.2). The unit has acted upon nothing. Finish the update, or install a release that knows the version; the unit goes on by itself then. Until that release is there, do not restart the instances that are still running, because some units read their entries at the start.

## Security notes

- What an entry says about people is never written, logged or answered in plaintext. Each person has an encrypted part under their own ring in K18; when the ring is destroyed, the part is gone and the proofs stay.
- An entry's source is the name in the caller's certificate, its principal and actor are those of the forwarded token. Only K02 and K14 may name people without one.
- Reasons for a refusal name fields, never their values.
- A component that may not write a type, or that names a person without that person's token, is refused, and K13 records that as `system.refused` in its own chain. If it cannot, it answers with a halt.
- A component finds only the entries of its own units, `k09-ingest` for example also those of `k09`; those of others are not there for it (404). To find them without a run it names one type and a time.
- With a person's token K03 decides about the area before anything is read. The answer has only entries of that area and does not mention others, nor entries without an area (LLD, L13-5).
- Tree and proofs hold only hashes. Proofs need no certificate, the unsigned tree only `k13-checkpoint` gets.
- An entry that no longer fits the tree stops the chain as soon as somebody reads it, at the latest the patrol, and is not shown. So does a row of the index that says something else than its entry. So does a tree that does not contain the one before it, and at the start one that does not contain the tree of the last checkpoint. That checkpoint counts only with both its signatures, so whoever changes log and database of the checkpoints together still needs the keys in K18.
- A new epoch begins only when the unit itself finds that entries are lost, and only with the permission in its settings. No caller can begin one or write its first entry. Who can change the settings and the stores can bring one about, but then its first entry names the loss, `k13-checkpoint` signs that only if it is no less than what was signed, and two people have to agree before anybody else can write.
- Without any checkpoint the log is taken as it is, because a new installation has none. `k13-checkpoint` writes a warning when such a log is not new.
