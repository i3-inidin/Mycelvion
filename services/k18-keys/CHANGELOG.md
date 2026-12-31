# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Changed

- The use of a destroyed key is refused with `forbidden.destroyed`. `forbidden.state` now means a key that is only locked or replaced.
- The way to the database is the library rust-store, which all Rust units share. Settings and behaviour stay the same.

### Added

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
