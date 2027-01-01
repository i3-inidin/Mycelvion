# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Changed

- An erasure names the keys of the evidence chain only for the years since that chain began, and no longer for every year since 2026.
- A certificate that K18 gives for two orders is in the evidence chain and in the proof package once.
- The fact sheet says of a purpose that agents cannot have "Not for agents". "For only people" was wrong for purposes of components, such as `ingest`.

### Added

- The fact sheet of the installation, for everybody who uses it, as markdown or JSON: what the platform is for, how people keep control, what the assistant cannot do, purposes, models and providers, and where data about people is kept. It follows the configuration, and every change is in the evidence chain.
- Records of processing, one per purpose, for data protection and the review role.
- Pilot mode of an area with a start, an end and the groups that take part. It tells people and limits nobody; health says when a pilot is over and nobody has ended it.
- Requests and legal holds go three years after their end (`KEEP_DAYS`), unless a hold in force names the person.
- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Requests of people: K17 asks the holders, K02 first in an erasure, takes their confirmations, asks those again that do not answer, whose data a legal hold has kept, or that have confirmed before K02 has erased the person, and says after 14 days who is missing.
- Decisions of the controller: what a holder has left open is settled, with the erasure of single objects in K09, or a request is refused.
- Destruction of the keys of a person at the end of an erasure: K17 orders it from K18 when every holder has confirmed, shows how far it is and keeps the certificates.
- Proof package: when nothing else is left to do, K17 proves its entries about the request with a checkpoint of K13, signs the package with the certificates of K18 and ends the request. The person concerned and the data protection officer can fetch it.
- Data of an access request: for seven days the person concerned gets what every holder has about them, page by page and straight from the holder. A holder without an export in the registry can no longer name one in a partial result.
- K09 hands over what it has about a person.
- A holder whose database came back from a backup learns which erasures it has confirmed (`listErasures`) and says what has become of data that had come back; the request shows it as `repetition` (`k17.privacy.v1` 0.9). The proof package of an erasure says what a restore means for it.
- A holder can ask whether it may still act on a request (`checkRequest`), because one that came back with a backup can have been refused since.
- Only the unit whose name is the number of a component confirms, checks and lists for it, no connector and no other unit.
- Legal holds: two people set and release them, holders and K18 ask for them before they delete, also what belongs to an external party, whom no hold can name, and reviews that are due are announced, as is what people have decided (`k17.events.v1` 0.4).
- K17 compares its database with its own entries in the evidence chain, at each start and every minute (LLD 3.6). After a restore a refused request is refused again before anybody can erase, a confirmed legal hold is in force again, and the health report and the log say how many erasures, legal holds and other requests the database lacks. Until the first comparison holders get `k17.halted.comparison`, and nobody learns that no hold keeps the data of a person as long as a hold is lacking (`k17.privacy.v1` 0.11, `k17.errors.v1` 0.4). `LOSSES_HANDLED_UNTIL` says that people have dealt with what K17 had found by then; the evidence chain has it as `k17.loss`. The first start after the update reads everything that K17 has ever written, and can count old openings that had failed as lacking (README).

### Fixed

- A checkpoint by a key newer than those in memory was an unusable answer of K13 for up to a minute. Now K17 reads the keys again first. After a halt of the key this takes until the next checkpoint, about a minute (K13 LLD 4.1).
- K17 asks K18 until the destruction of a key is in the evidence chain, and only then counts the key as destroyed and writes `k17.erasure`. Before, it stopped as soon as the key store had destroyed the key. If K18 was put back to an older backup in between, the key worked again and nobody asked. A request shows the entry (`evidence`, `k17.privacy.v1` 0.13), and the health report says when one has been missing for an hour. If K18 says later that there never was a key of which it has given a certificate, the request shows both answers (`contradicted`) and stays open. `nothing_held` of a key means that K18 knows of none, and the contract and the proof package say so now: a restore before the erasure can have lost it (LLD, L17-21).
- For erasures that ended before this change K17 does not ask again. K18 goes on sending its entries by itself, so a key can only be there again if K18 was put back to a backup before its entry was written. To check it, compare the certificates in the entries `k17.erasure` with the entries `k18.key.destroyed`: each one has to have its entry.
- When its database lacks an erasure or a legal hold of the area that the evidence chain has, K17 lets people open or set it again although K02 has erased the person (`k17.privacy.v1` 0.12). That is so after a restore, and after an opening that failed when its entry was written already. Before, the other holders kept what they had, because nobody could open the erasure. Until the first comparison after a start nobody can open an erasure for somebody else or propose a hold (`k17.halted.comparison`). The log names a refused erasure that the database lacks.
- A checkpoint by a key newer than those in memory was an unusable answer of K13 for up to a minute. Now K17 reads the keys again first. This is only about reading such a checkpoint; after an emergency rotation K13 makes no new checkpoints yet (K13 LLD, L13-8).
- A legal hold keeps an object also when it belongs to somebody else than the person of the request. The decision is refused with `k17.conflict.legal_hold`, which names the objects and not the person.
- The entry about a decision, with the number and the hash of the chosen objects, is written before K09 erases them. Before, the objects could be gone without any proof of who had decided it, if K13 failed in between.
