# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The signer: compares the tree with the last checkpoint every 5 seconds, signs it every minute or after 10,000 entries, and halts when the tree contradicts what was signed.
- The register of all checkpoints and of the keys that signed them.
- `latestCheckpoint`, `getCheckpoint` and `health`, with an entry for every call that is refused.
- The events `k13.checkpoint.created` and `k13.halted`.
- Time stamps by RFC 3161 every 15 minutes, from one authority or a second one, with the entries `k13.timestamp` and `system.timestamp.gap` and the event `k13.timestamp.received`.
- `health` names the checkpoint with the last time stamp, so that whoever checks the installation can read it, and says since when time stamps are missing.
- The configuration of an installation, one document of the contract `k13.configuration.v1`: which authorities are asked, whose certificates count, and how often.
- Checkpoints that were kept outside of the installation (`known_checkpoints`): after a restore of log and register from the same backup they show whether entries are lost.
- `latestCheckpoint` can also return the last checkpoint that has a time stamp of its own (`stamped`).
- The change to a new epoch after a restore that has lost entries: its first entry is compared with the register, and the tree that came back is signed together with the new one. That entry may name more lost entries than were signed, and need not name a time stamp from the hour before it.
- The first entry of a new epoch counts only when `k13-acceptor` of this installation has written it.
- `latestCheckpoint` can be limited to an epoch (`epoch`) and to trees of a size (`within`).
- The entry `k13.timestamp` names the epoch of its checkpoint.
- After a halt of the key for checkpoints the signing goes on: K18 confirms that it has signed the last checkpoint by the locked key, the new key signs the next one, and the entry `system.checkpoint_key` says so. Without a record in K18 the unit halts with the new reason `checkpoint_key`. Only a new epoch begins without one, and then the log and the entry (`confirmed: false`) say so. A last checkpoint by a key that K18 does not know gives the same reason now; before, the unit was `delayed` for good.

### Fixed

- A key of K18 that is replaced while a checkpoint is made, or that another process has already signed with, no longer costs an attempt: the unit reads the keys again and repeats the comparison and the signature, once.
- An entry that waits for K13 during an update of the unit is sent with the version of its type with which it was made. Before, it got the number of the new version, whose fields it does not have.
