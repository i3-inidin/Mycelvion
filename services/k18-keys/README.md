# k18-keys

## Purpose

The key service: the only way to the keys of an installation. It signs, wraps and destroys by rule and keeps a journal of every use. Design: [HLD](../../docs/components/K18-keys-package-operations/hld.md), [LLD](../../docs/components/K18-keys-package-operations/lld.md) sections 1 to 4. Its certificate carries the name `k18`.

**Built:** all operations of the contract, the rotation of all keys, the destruction of versions that nobody needs any more, the takeover of the journal by K13, the comparison with the destruction list after a restore (LLD 6.2), and two key stores: OpenBao, and one for development. **Not built yet:** nobody is told of a new, locked or destroyed key or of a finished section by an event, and the key stores Sigillarch, Azure Key Vault and PKCS#11 are missing, together with the wrapped post-quantum keys that a store without ML-DSA needs (LLD 4.11).

`src/domain` decides without input and output: the key rules, who may do what (`admission`), rings, key versions, the rate limit, the hash chain of the journal and its sections, and the order of every use (`facade`). `src/adapters` connects it with the database, the evidence chain of K13, the halts of K14, the legal holds of K17 and the key store. `src/api` is the contract over HTTP.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.key-service.v1` | 0.8 | provided |
| `k18.errors.v1` | 0.4 | the errors of the unit |
| `k18.key-rules.v1` | 0.9 | which component may do what with which key; compiled in |
| `k02.identity.v1` | – | called through [rust-trust](../../libs/rust-trust/README.md) for the list of revocations |
| `k13.evidence.v1` | – | called through rust-trust; every section of the journal and every destruction is an entry there, and so is every lock of a signing key; the unit reads its own entries about both |
| `k14.halt.v1` | – | followed through rust-trust; the facade asks before every use, because some purposes go on during a halt |
| `k17.privacy.v1` | 0.7 | called: `checkLegalHolds` before the data of a person ends |

## Run locally

The unit runs in a container with the other units of an installation. It needs only K22 and its own database to start (I-23). `tools/containers/build.sh services/k18-keys` builds the image. Without another key store its keys are in the file `keys.json` of the state directory, which only the profile `development` allows. That works for one instance, and only as long as directory and database stay together: a key that is in the database but not in the file answers `k18.halted.store`.

## Test

`cargo test` in this directory. `tests/contract` asks for every operation while everything around the unit is away. `tests/integration` runs the whole unit with PostgreSQL and OpenBao in containers, so Docker must be there.

In CI the whole platform runs together, and `stand check keys` ([stand](../../tools/stand/README.md)) lets every component use its keys with the client of the Go units, certificates of K22 and tokens of K02.

## Configuration

Only the settings of every unit ([rust-service](../../libs/rust-service/README.md)), of the trust kernel ([rust-trust](../../libs/rust-trust/README.md): `K02_ADDRESS`, `K13_ADDRESS` and `K14_ADDRESS`) and of the database ([rust-store](../../libs/rust-store/README.md)), with the prefix `MYCELVION_K18_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K18_ISSUER` | – | Address of K02 as it stands in access tokens |
| `MYCELVION_K18_K17_ADDRESS` | – | Address of K17, which knows the legal holds |
| `MYCELVION_K18_BACKUP_RETENTION` | `720h` | How long the longest-lived backup of the key store or of this database is kept, from `1h` to `87600h`. It stands in every destruction certificate, so it must not be shorter than the truth |
| `MYCELVION_K18_STATE_DIR` | – | Directory in which the key store for development keeps its file; not needed with another one |
| `MYCELVION_K18_STORE` | `test` in the profile `development` | The key store: `openbao`, or `test`, which no other profile may have |
| `MYCELVION_K18_K18_STORE_ADDRESS` | – | Address of OpenBao; it must speak the TLS of the installation and show a certificate with the name `k18-store` |
| `MYCELVION_K18_STORE_MOUNT` | `transit` | Path of the Transit engine there |
| `MYCELVION_K18_STORE_TOKEN_FILE` | – | File with the token of the unit there. It is read again for every request, so it can be replaced at any time |

## Operations

- **Health** as in every unit. Without its database, or while no key of the store works, the unit is not ready and names the program it waits for (`k18-database`, `k18-store`); it goes on by itself when they are back. Purposes that the store does not serve are a notice. Without K02, K13 and K14 the unit is ready, because they need it to start. Without K14 it uses only the keys whose rule goes on during a halt.
- **Keys:** at its start the unit creates the missing keys of the catalogue and lets the keys of every purpose work once. A purpose whose keys do not work answers `k18.halted.store` and gets another chance every 30 seconds. The instance that has created a new key for it tries within seconds.
- **OpenBao** needs a Transit engine for K18 alone, the policy [`policy.hcl`](src/adapters/openbao/policy.hcl) and a token with it: `bao secrets enable transit`, `bao policy write k18-keys policy.hcl` and `bao token create -orphan -period=24h -policy=k18-keys -no-default-policy`. The unit renews the token; when it cannot, the log says so once, and the keys work until the token ends. With several nodes the address must lead to the active one. While OpenBao is sealed or away, no key works. Its storage and the database of the unit belong together, so back them up together. The key store cannot be changed later: keys of another one answer `k18.halted.store`.
- **When the key store does not have the keys of the database,** nothing is destroyed or created there. The notice `upkeep` or an answer `k18.halted.store` names the key of `k18.journal` that does not work; the reason is in the log. Without this key no section of the journal is signed, so after 15 minutes all keys but those of K13's checkpoints stop. K18 has no way out of this by itself:
  1. Change nothing in the database, and delete nothing in the key store. Check the address, the Transit engine, the token and the storage: usually it is another store, or its storage is not there yet. When the right one is back, K18 goes on by itself.
  2. If the right store is lost, or lacks this key, put the database **and** the storage of the key store back from one backup, both from the same time. That is a restore like every other (LLD 6.2): what was created after the backup is gone, and what it sealed does not open any more.
  3. Without such a backup there is no way to go on with this version (LLD 9, L18-11). Do not remove rows by hand: K18 would take the store for the right one, and would say of lost keys that it has destroyed them.
- **A new database needs a new Transit engine.** Before the first key of `k18.journal`, K18 asks whether the key store has one already. If it has, and this database has not begun it, K18 creates nothing, and `not served` says so: old keys would come back as new ones, also those that were locked for good. Put the old database back beside its key store, or give the new one an empty engine.
- **Upkeep:** one instance at a time rotates the keys by their age and replaces those that K14 has halted. A lock in the database says which one it is; when it ends, another one takes over within seconds. While something of it fails, `upkeep` is a notice, and the next attempt comes after 30 seconds. Every new version and every lock is in the journal with the caller `k18`. A halted signing key stays locked for good. K13 gets the entry `k18.key.locked` for it; while that fails, the key is locked all the same and `upkeep` is a notice, and until then a restore can undo the lock.
- **Destruction:** `destroy` locks the versions in the same moment as it accepts the request, and then lets the store destroy them, signs the certificate and writes the entry of K13. The certificate has its proof (`evidence`) only after that; until then a restore can lose the destruction. What fails on the way is repeated by `upkeep`, first after a minute; until then the certificate says `requested`. When the notice `upkeep` says that the key store `does not show that it has the keys of this database`, the unit has perhaps reached another store or one without its storage: the point **When the key store does not have the keys of the database** above says what to do. A ring that stays `requested` cannot be used and not be created again. When data ends, every order gets its own certificate, also for a ring that the unit does not know (`versions` is empty): it holds for all versions up to `until`, and after a restore the unit destroys those that come back (LLD 4.8). The table `ring_ends` has these ends from K13; do not remove rows. The table `destructions` has all certificates and must be in every backup. Replaced versions whose time is over go in the same way.
- **Tokens, signatures and rings stand still after a start without K13, when the database was not in use for five minutes. That is no fault** (I-03): `k18-keys` does not know then whether one of these keys was destroyed or locked. A simple restart stops nobody, except that no ring is created before the comparison; `health` then says `degraded` and `not compared yet`. In the other case, all rings and all purposes that sign, except `k01.edge-tls`, `k13.checkpoint` and `k18.journal`, answer `k18.halted.evidence`, `health` says `degraded`, and the notice `destruction list` has the reason; it is there from the start until the first comparison is done. The unit is ready all the same, because K13 needs it to start. Do not change the database, and a restart does not help: bring K13 back, and the keys work again within seconds. K13 may be away while the unit runs; then the notice alone stops nothing for 15 minutes. After a simple restart without K13, a key that was destroyed or locked in the last minutes before a restore can work for up to 15 minutes, until K13 answers or everything stops. A locked version of `k13.checkpoint`, `k18.journal` or `k01.edge-tls` works in both cases until K13 answers: with one of `k18.journal`, certificates of destructions are signed as well.
- **The number of a version** is the time of its creation in minutes since 1970 (LLD 4.7), so numbers of one key have gaps, and no restore gives one away twice. When the notice `clock` names a version whose number is more than an hour ahead, set the clock right. If a clock was ahead when this version was created, nothing can be repaired: the notice goes when the time has reached the number. Until then the next versions only count on, and a restore can give their numbers away a second time.
- **After a restore** of the database (LLD 6.2) start all instances again. Each one reads in K13 what was destroyed or locked for good, at its start and every minute, and locks what works again; `upkeep` destroys it after the halt of the restore. Put the storage of the key store back together with the database: the comparison looks at the table of keys, and a key that is only in the store again is not noticed. A destruction that was only begun in the backup is done again and gets a second entry in K13 under the same certificate; the later one counts. Whoever had asked for a destruction and has no answer yet asks again. They get a certificate also when the ring is destroyed or gone by then.
- **The notice `decision`** names certificates of keys that were destroyed because somebody else may know them, and that a restore has brought back together with data sealed with them. They are locked, and new data gets a new version. Nobody but a person decides about the old data: order the destruction of the version again (`destroy` with the reason `compromise`), and its data is lost for good. An operation that opens it once more does not exist yet (LLD 9, L18-8).
- **When the notice `destruction list` names an entry of K13 or a certificate,** K13 answers, and K18 cannot use the answer. Instances that have compared before go on; one that starts keeps tokens, signatures and rings closed until somebody has dealt with it.
  - `k13 does not say what … has destroyed`: an entry from before version 2 of its type, whose certificate this database does not have. Find the certificate, in the proof package of K17 (`certificates.json`) or in a later copy of the table `destructions`. Add every version that it names, with `ring` or `key` and its reason, and K18 goes on by itself:

    ```sql
    INSERT INTO destruction_list (reference_hash, certificate, subject, reason) VALUES
        ('sha256:' || encode(sha256('<key>@<version>'::bytea), 'hex'), '<certificate>', 'ring',
            'data_subject_erasure');
    ```

  - `this unit may not write the type`, `has destroyed what k18 never does` or `is locked, which does not sign`: somebody has used a certificate of K18 to write about keys. The first one K13 should have refused; the [README of `k13-acceptor`](../k13-acceptor/README.md#operations) says what to do there. Nothing was destroyed or locked because of it. Halt the unit with that certificate, find out who it was, and do not make the entry fit: entries stay for good, so K18 needs a new version of the program that knows this one entry, by the hash in the message. **Do not restart the running instances of `k18-keys` until that version is there.** An instance that has compared before goes on; every one that starts reads the entry and stays closed for tokens, signatures and rings. No setting skips an entry: whoever can change settings could then have a true destruction skipped, too, and a restore would bring the key back.
- **The log says `this release does not know version … of the type`:** a later `k18-keys` has written the entry, and this one did not know the version before (K13 LLD 2.2). Nothing was destroyed or locked because of it. Install the version that knows it, on every instance. **Do not restart the running instances until that version is there:** as above, one that has compared before goes on, and one that starts stays closed.
- **Update from a version before the destruction list:** first K13, then K18. K13 refuses a type, and a new version of one, that it does not know; the destruction or the lock is done all the same, and its entry waits and is repeated.
- **Refusals:** the reason of every refusal is in the journal with the run of the call, except when a component uses a purpose too often.
- **Log and measurements** as in every unit, without content. The unit has two fixed connections to its database, so it does not report `database.connections`.
- **Schema:** the unit brings its database to its own version when it starts, one step after the other (`src/adapters/database/migrations`). A step that has run never changes. An older program refuses the database of a newer one.
- **Journal:** the table `journal` has chains named `k18-<id>`. An instance begins one with every connection to its database and after a day, and nobody goes on with that of somebody else. Many short chains mean that the connection breaks often.
- **Takeover by K13:** the instance that keeps house makes sections of all chains, each of 1,000 entries or of a minute, signs them and hands them to K13. Entries and signatures stay for 30 days; then the table `removed` says how far a chain is gone. That is about 200 MB of signatures for each running instance. While something of it fails, `evidence` is a notice. The measurement `outbox.age` is the age of the oldest entry that K13 does not have.
- **After a restore K13 can have more of the journal than the database.** The unit finds that out by itself at its start and writes an entry `k18.journal.loss` for every chain that has lost its end; the log says `entries are lost`. The entry names the last number that is still there and the last one that K13 knows. What was done with keys in between is in no database any more; the callers have the places and hashes of their entries.
  - `k13 has another entry … of the journal of …` in the notice `destruction list`: somebody has changed the journal in the database, or has removed entries from it. An instance that starts does not get further. Find out who did it, and restore the database.
- **When K13 is 15 minutes behind,** only the keys that K13 needs for its checkpoints work, `health` answers `halted`, and everything else gets `k18.halted.evidence`. It goes on by itself when K13 has caught up. When the reason is an entry that does not fit its chain, somebody has changed the database. The log names the entry, and the unit does not go on by itself: find out who did it, and restore the database.

## Security notes

- A call needs the certificate of a consumer of the contract. Only the verification keys can be read without one.
- The unit shows its database both its certificate and a password, and accepts only the server with the right name. The database holds no key material.
- Whoever has the token for OpenBao, or administers OpenBao, can use the keys without their rules and without the journal. So nobody but the unit may have the token, and the audit log of OpenBao must be on.
- A trigger keeps the program from changing the journal. Whoever has the rights of the unit can remove it; what they change then no longer fits the chain, or the section that K13 has.
