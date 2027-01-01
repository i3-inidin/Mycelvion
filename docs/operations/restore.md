# Restore from a backup

| | |
|---|---|
| **Status** | Draft |
| **Scope** | Databases of the units, the key store and the log of the evidence chain, from a backup of the same installation, at sites A, B and C |
| **Tried by** | `stand check restore` in every acceptance run ([test installation](../../tools/stand/README.md)): once only the databases are put back while the evidence chain is whole, and once databases and log from the same backup |

One order for the whole installation. Why each step is needed is in the designs that it links: [K13 LLD 6.1](../components/K13-evidence-chain/lld.md), [K18 LLD 6.2](../components/K18-keys-package-operations/lld-operations.md) and [ADR-0032](../decisions/ADR-0032.md).

**Everything in section 2 is done by hand.** No program goes through these steps, none checks whether a step was forgotten, and nobody tells the units that something was put back. A unit notices it only when it starts. That is why every instance has to start again, and why each step names what shows that it is done.

Who: **C** customer IT (at site C INIDIN OÜ), **H** two people who may halt the installation (`halt-installation`), **A** the administrators of policy sets, features, secrets and knowledge, **P** everybody for their own things.

---

## 1. Before anything happens

| What | Who | Rule |
|---|---|---|
| Order of the backup | C | All databases first, that of `k13-acceptor` last, then the storage of the key store, then the volume of the log of `k13-acceptor`. A log that is ahead of the databases is filled in again. A database ahead of the log looks like a loss. The one of K05 before the one of K09, so that no kept answer cites what the copy of K09 does not have. The one of K17 after those of all units that keep personal data: K17 may be ahead of them, never behind. What it does not know, nobody erases again |
| Not in the backup | C | The volumes of K14: an old set of halts must not come back (K14 LLD 3.8). The databases of the guardians: they begin empty (K20 LLD 2.5) |
| Settings of the database server | C | A copy of the databases contains neither the roles and passwords of the units nor settings such as `max_connections`. Keep them with the configuration. If the server stays and only its databases are put back, it keeps them |
| The name of the installation | C | `INSTALLATION` in the settings of every unit stays what it was, on other machines and at another site, too. Under another name K13 halts, or, if `k13-checkpoint` has lost its database as well, no unit finds its own entries and nothing is repeated. Compare it before step 6 ([installation guide, 2.1](installation.md#21-the-order)) |
| Checkpoints outside | C, internal audit | Fetch the last checkpoint and the last one with a time stamp regularly, and keep them where no backup of the installation can change them ([k13-checkpoint](../../services/k13-checkpoint/README.md#operations)). They are the only thing that shows a loss when everything comes from the same backup |

## 2. The order

| Step | Who | What | Done when |
|---|---|---|---|
| 1 | H | Two people halt the installation in K01. If the volumes of K14 are lost as well, K14 begins with such a halt by itself (`after-loss`, K14 LLD 3.8) | The halt is `active` |
| 2 | C | Stop every unit that has a database, and the workflow engine `k07-temporal` | None of them runs |
| 3 | C | Keep a copy of the log, the key store and all databases as they are now | The copy is outside |
| 4 | C | Put the databases back, and with the one of K18 the storage of the key store from the same backup. The two always go together: a destroyed key that is only in the store again is noticed by nobody. Never start K13 with an empty log and empty databases beside a K18 that is kept: it would begin like a new installation, and nobody would see the loss ([K17 LLD 3.4](../components/K17-codetermination-privacy/lld.md)). **Leave the log of the evidence chain and the databases of `k13-checkpoint` and K17 as they are, if they are whole.** Then nothing is lost for good that the chain knows, and K17 still knows who was erased, which requests were refused and which legal holds are in force. If the database of K17 is lost, take its newest backup, also when it is newer than those of the other units, and never an older one. Whoever makes a database anew for this runs `REVOKE CONNECT ON DATABASE <name> FROM PUBLIC` on it before any unit starts, because PostgreSQL lets every login into a new database | Every database that was put back has the state of the backup, and only the login of its unit may connect to one that was made anew |
| 5 | C | Only if the log or the database of `k13-checkpoint` had to be put back: write the two checkpoints from outside into `known_checkpoints` of `k13-checkpoint` | Its readiness report in step 6 names no fault with them |
| 6 | C | Start K18, K13, K02 and K03. They are the first, because all others need them. Until K18 has compared its keys with the chain, tokens and rings answer `k18.halted.evidence`; that is no fault (K18 LLD 6.2) | K13 is ready: nothing is lost, go on with step 8. Or it halts with `consistency`, and its readiness report says how many entries are missing. With `checkpoint_key` it halts when K18 is older than the last checkpoint: put a newer backup of K18 and its key store back ([k13-checkpoint](../../services/k13-checkpoint/README.md#operations)) |
| 7 | C | Entries are lost: look for a newer backup of the log first. If there is none, permit a new epoch with the three settings of [`k13-acceptor`](../../services/k13-acceptor/README.md#operations) and start it again | `health` has the new epoch, and the notice `epoch` waits for two people. If it says that K18 has no record of a checkpoint, nobody knows whether what came back is genuine: the two people of step 9 decide whether to go on without that proof, and look for a newer backup of K18 first ([k13-acceptor](../../services/k13-acceptor/README.md#operations)) |
| 8 | C | Start K17, and then all other units that have a database, every instance. Whoever keeps personal data asks K17 at its start whom to erase again (K17 LLD 3.6). The units repeat at their start what the chain knows. Do not wait until they are ready: after step 7 some cannot be before step 9. **K12 comes last,** when K02 has compared its people with the IDM once. Until then K02 can call somebody gone who has come back since the backup, and K12 would destroy their personal store for good (K12 LLD 8). If the database of K17 was put back and the chain has lost entries too, an erasure that was refused since begins as soon as K17 runs, and nothing inside stops it. Whoever knows of such a refusal decides before this step whether to go on | No instance from before step 2 is left. For K12: the log of `k02-reconciler` has `compared the directory with the IDM` with the outcome `complete` since its start, for every IDM |
| 9 | H | **Decide before this step that the backup is the right one.** Soon after the halt is released, K09 removes from its indexes what the restored database does not know. Whoever goes back to the copy of step 3 later has documents that no search finds, and K09 cannot build an index anew yet. Two people release the halt. They sign in anew, because their sessions may be lost. In the first minute after step 8 the answer can be that something is halted or missing, because units still get what they need from each other: try again. In the test installation the answer was yes 7 s after the last start. If it is the same after a minute, look at the readiness reports | The halt is in `observation`, every unit becomes ready, and none has the notice `erasures from before a restore` any more. Until it is gone, a unit can still show data of somebody who was erased. **If K17 says that the database lacks legal holds,** no unit can erase anything again yet, so the notice stays and some units do not become ready. Then go on with step 10 all the same: this ends there |
| 10 | A, P, C | **At once**, while actions are still stopped by the observation: look at everything in section 3 that the platform does not repeat, and do it again. If the database of K17 was put back, begin with the legal holds and go on with the erasures. To order a hold again is not enough: when everything is there, C sets `MYCELVION_K17_LOSSES_HANDLED_UNTIL` to the time in the notice of K17 and starts it again ([k17-privacy](../../services/k17-privacy/README.md#operations)) | Each administrator has said so. After a loss at K17 its notice that the database lacks something is gone, then `erasures from before a restore` at every unit, and C has taken the setting out again |
| 11 | C | After step 7: take the three settings out and start `k13-acceptor` again | It is ready without them |
| 12 | C | Make a new backup, in the order of section 1. The old one must not be used again: after a new epoch it would have no way on | The backup is outside |

**If a step fails, stop there.** Everything that a unit reports after it may only follow from the half restore, so do not look for the fault in that unit. The halt stays in force and nobody releases it. Until step 7 is done, begin again with step 2: the backup is unchanged, and step 3 has kept the state from before. After step 7 the new epoch stays: repair the step that failed and go on with it.

**Why step 10 is after the release.** During a halt K18 lets nobody look at features or secrets or change them, and K03 lets nobody look at policy sets or change them: only a halt itself can be ordered, confirmed and released (K14 LLD 3.9). So between step 9 and the end of step 10 a right, a feature or a secret counts that somebody had taken away after the backup. Have the administrators ready before step 9. Actions stay stopped during the observation, 60 minutes if nobody chooses another time; reading and answering do not.

## 3. What is left of what happened after the backup

| After the backup | The chain is whole | The chain has lost it too |
|---|---|---|
| A feature was switched off | K18 repeats it | It is on again: switch it off |
| A secret was destroyed | K18 repeats it | It can be read again: destroy it. If it had leaked, only the system outside ends it |
| A key or the ring of a person was destroyed | K18 locks it at its start and destroys it again after the halt. One that somebody else may know stays locked, and the notice `decision` asks for a person ([k18-keys](../../services/k18-keys/README.md#operations)). Whoever had no answer yet asks again | It is there again, and nothing inside shows it: whoever has the certificate asks again |
| A signing key was locked for good, because K14 had halted it | K18 locks it again before it signs anything. Only the keys of the checkpoints, of the journal of K18 and of the web address do not wait for that comparison (K18 LLD 6.2) | It signs again: halt it once more |
| A key or the ring of a person was created | It is gone, and so is what it has sealed. K13 creates a missing ring anew. For the personal store of a person at K12 an administrator decides (K18 LLD 6.2) | The same |
| A secret was stored | The value is gone: store it again | The same |
| A policy set was put into force, or rejected | K03 halts the area until people put it right (K03 LLD 5.4) | The version of before counts again, or an approval: the policy administrators of each area compare |
| A conversation was deleted | K05 repeats it | It is there again: its person deletes it |
| A document was deleted at its source | K09 repeats it before it answers | It is found until the connector looks the next time |
| A document was taken in | The connector reads it again, and it gets a new ID. If a kept answer cites the old one, K05 holds back what rests on it until the conversation ends (K05 LLD 3.4) | The same |
| Knowledge was deleted by people | K09 repeats it before it answers | It is there again: delete it |
| An action token was issued or used | K19 begins a new epoch: no token from before counts | The same, if K13 has found the loss. If the database of `k13-checkpoint` was put back too and there is no checkpoint from outside (step 5), nobody finds it, and a token from before counts until its own end, at most 180 s after it was issued |
| **Somebody signed out, or was cut off** | **The session counts again.** K02 does not compare its database with the chain ([K02 LLD part 4](../components/K02-identity/lld-sign-in.md), L02-19) | The same: suspend again whoever was suspended after the backup. The comparison with the directory finds only those who are disabled there |
| **A delegation or standing order was revoked** (from stage 2) | **It counts again**, for the same reason | The same: its person revokes it |
| **An agent was suspended or retired** | **It is active again, with what people let it do.** K02 does not compare its agents with the chain, and nothing says which agents this concerns. In step 10 the owners and the administrators of each area look through the active agents and retire or suspend again those that they had stopped; the responsible person can suspend as well | The same |
| A person was erased, or a legal hold ordered | It depends on the database of K17: see below | The same |
| Anything else that somebody wrote | Gone | Gone |

**What K17 knows** about people is in its database only, because its entries in the chain have the request or the hold and not the person. With these entries K17 finds after its start what its database lacks, and its health report counts it (K17 LLD 3.6). Its log has the identifier, the kind and the area of each, and the area leads to the officer who knows more. What the chain has lost too, it does not miss:

| After the backup | The database of K17 was left as it is | It was put back, the chain is whole | The chain has lost it too |
|---|---|---|---|
| **A person was erased** | Every unit that keeps personal data asks K17 and erases them again. K13 does not ask yet (K17 LLD 3.6, 9) | K17 says that an erasure is lacking, but not whose. The data protection officer opens it again. Who it was is in the proof package, if somebody kept it outside, and in the papers of the officer. If the person opened the request themself, whoever has `audit.read` for their area finds the entry `k17.request` with the change `opened` | No notice says so. Only the papers of the officer and a proof package that somebody kept outside show it |
| An erasure was requested and is not finished | It goes on. K17 asks a unit that has lost it again after six days at the latest | It goes on if the backup of K17 has it. If not, the same as above | It goes on if the backup of K17 has it. If not, the same as above |
| **An erasure was refused** | It stays refused: every unit asks K17 before each step | K17 refuses it again before anybody erases. The words of the decision are lost | If it was open in the backup, it is carried out, and nobody can decide about it during the halt |
| **A legal hold was confirmed** | It counts | It counts again if the backup has the proposal. If not, K17 says that a hold is lacking, and until people say that this is done nothing is erased anywhere. The legal hold officers order it again, with two people | It does not count, and no notice says so. The units delete at the end of retention meanwhile, so the officers order it again at once |
| A legal hold was released | It is released | It is in force again: release it again | The same |
| Somebody asked for their data | The request says that the data is there, but a unit that was put back does not know the request. The person asks again | K17 says that a request is lacking. The person asks again | The person asks again |
| A pilot was begun, changed or ended | It counts | The setting of before counts: set it again | The same |

Whoever came to the installation only after the backup gets a new pseudonym at the next sign-in. A legal hold that names the old one does not reach them any more: order it for the new one.

## 4. What nobody can know

- **What happened in the lost range.** The first entry of the new epoch has its first and last number that a checkpoint or the index knew. Entries after it may be lost as well.
- **What a component has lost together with the chain.** Both come from the same backup and fit together, so no unit reports anything. This is why step 10 is done by people.
- **What keys were used for.** K18 loses its journal since the backup together with its database. The chain has only the hashes of it, and K18 writes an entry `k18.journal.loss` for each part that is missing (K18 LLD 4.6). If the chain has lost it too, only the lost range shows it.
- **What was done outside.** An action that was carried out in another system in the lost range is only in the log of that system.

The lost range and the reason stand in the evidence chain for good. An auditor sees them in every audit package, and the verifier says them (K13 LLD 5.3).
