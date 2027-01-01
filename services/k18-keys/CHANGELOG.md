# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Changed

- The use of a destroyed key is refused with `forbidden.destroyed`. `forbidden.state` now means a key that is only locked or replaced.
- The entry `k18.key.destroyed` also says how much is destroyed, why, and which versions, each by the hash of its reference. An entry from before counts only while the database still has its certificate.
- A ring that is being destroyed as a whole gets no new version because it is locked.
- `destroy` returns the certificate of the last destruction when nothing of a ring or key is left, whoever asked for it, unless data is to end.
- The way to the database is the library rust-store, which all Rust units share. Settings and behaviour stay the same.
- K01 can open its sessions during a halt (`k01.data` in the key rules), so that people can end it.
- New versions of a key get the time as their number, in minutes since 1970, and at least one more than the last. A database that was put back gave numbers away again whose keys it had forgotten, and what these had signed then looked forged. Two instances that create the next version at the same moment still agree on one. The notice `clock` names a version whose number is more than an hour ahead of the clock. During the update, instances of the version before cannot create versions any more; they go on signing.
- When a ring is destroyed, the entry `k18.key.destroyed` also names the versions that were destroyed before it.

### Fixed

- The end of data holds for a whole ring up to a number, and the certificate and the entry `k18.key.destroyed` (version 3) name it (`until`). An erasure of a ring that a restore had lost was answered with `invalid.not_found`, and one whose newest version was lost got an older certificate: a later backup then brought the key back, and nobody destroyed it. Now every order gets a certificate of its own, also for a ring that the unit does not know. Update K13 first.
- A version that the evidence chain calls destroyed and that the database does not know is refused with `forbidden.destroyed`, and no longer with `invalid.not_found`.
- After a start without K13 no ring is created before the first comparison. It could have got a number that the chain calls ended.
- A whole number in a request that is written like `2026.0` ends with `invalid.request` and its place, and no longer as a defect of the unit (`internal.unexpected`).
- A request for a ring whose versions were destroyed one by one, each after a compromise, was answered with `invalid.not_found`, so that K17 proved an erasure with "nothing held". It now gets a certificate for the whole ring that names all its versions, and after a restore they are destroyed again instead of only locked. A request for a version that ended with its whole ring gets the certificate of the ring.
- An erasure of a ring that was gone after a compromise got `invalid.not_found` when its versions had been destroyed one by one, so that K17 proved it with "nothing held", and otherwise a certificate that does not say that the data ends. It now gets a certificate of its own, and after a restore the ring is destroyed again instead of only locked. A legal hold counts for it. A request for a version that ended with its whole ring gets the certificate of the ring.
- The certificate and the entry about the end of data name all versions of the ring. Before, a newer version that had been destroyed already was missing in both.
- The verification keys of a purpose whose first keys were not made yet did not exist (`invalid.not_found`), so a unit that asked within the first seconds of an installation ended. Now the purpose is halted (`halted.store`) until K18 has made them.
- A purpose whose only key was locked at the start, for example after a restore, was refused for up to 30 seconds more although it had a new key. The instance that creates the key now lets it work within seconds.
- A key store that is not the one of the database, for example a new one, or one whose storage is not put back yet, says of every key that there is none. Destructions counted as executed then, although the keys could come back. A ring that was created there was gone again with that store. Now the keys of the journal have to work right before anything is destroyed or created.
- At the first start the keys of the journal come first, because they show which key store it is. An empty database beside a key store that has keys of another one took them over as new, also those that were locked for good. Now nothing is created then.
- An instance begins a new chain of the journal with every connection to its database and after a day, instead of going on with an old one. So a database that was put back cannot give the numbers of a chain away again. A chain that has ended goes as a whole after 30 days.
- The key for repeats of a section is the chain with its first entry, so K13 refuses another section of the same entries.

### Added

- The operations `getLockedKeys` and `confirmSignatures`: the component of a purpose learns which versions are locked, and whether K18 has made a signature. The key rule has to say `confirm`; for now only that of `k13.checkpoint` does. The first start with this version builds an index over the journal of the last 30 days. Nothing is signed until it is there, which takes longer the longer the journal is.
- After a restore the unit finds out which sections of the journal K13 has, and tells it with `k18.journal.loss` which entries the database has lost.
- After a restore of the database, destroyed keys stay destroyed: every instance compares the table of keys with the evidence chain, at its start and every minute. Before the first comparison, keys that can end do not work, unless K13 does not answer and the database was in use within the last five minutes. A destruction that the backup had only begun is done again and proven with a second entry. Only entries of this unit count, and only about keys that K18 destroys by its rules. A wrapping key that was destroyed for `compromise` is only locked, and the notice `decision` asks a person. Update K13 first.
- A signing key that was locked because of a halt stays locked after a restore: the lock is an entry in the evidence chain. All purposes that sign, except `k01.edge-tls`, `k13.checkpoint` and `k18.journal`, now wait for the first comparison, too. The entrance `k01.edge-tls` works before it, because the key store shows its algorithms with any key that exists.
- Every unit of the platform may read verification keys, as the interface catalogue says.
- The key `k18.secret` for the unit that keeps the credentials of components. K18 creates it itself, and it stops during a halt.
- OpenBao as key store, with the setting `STORE`. With it the unit starts in every profile.
- The operations `destroy` and `getDestructionCertificate`: a ring ends with a signed certificate and an entry in the evidence chain, unless a legal hold of K17 keeps it. Versions that nobody needs any more go in the same way. During a halt nothing is destroyed.
- The key `k20.data`, with which K20 hides the recipients it counts.
- The keys `k17.data` for the free texts of K17 and `k18.data` for what people write about feature switches.
- The takeover of the journal by K13: sections of 1,000 entries or of a minute, signed with both keys of the journal. Without it all keys but those of K13's checkpoints stop after 15 minutes. Entries that K13 has go after 30 days.
- New versions of keys: by age, at once for a key that K14 has halted, and with `rotateKey` for the key of the edge. A halted signing key is locked for good.
- The operations `sign`, `wrap`, `unwrap`, `createKey`, `getKey`, `jwksForPurpose`, `jwksAll` and `health` of `k18.key-service.v1`. Every use is checked by rule, person, halt and rate, and is in the journal before it happens and before its result leaves.
- Reports to K15: measurements, steps of runs and log lines.
- Health that names the program the unit waits for: its database, or the one that keeps the keys.
- The proof that the keys of every purpose work, and the keys of the catalogue, which the unit creates itself.
- The unit with identity, contract and errors; operations that are not built say so.
- What decides about a use of a key: key rules, key versions, rings, rate limit and the hash chain of the journal.
- The database of the unit: its schema, the table of key versions, and the journal, which every instance writes as a chain of its own.
- What the unit needs from a key store, and the key store for development, which keeps its keys in a file of the state directory.
