# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Items, their rights, their deletion and the sync state of sources, from the connector into the store and the metadata.
- Workers that read the texts of items, put their passages into the full-text index, and take deleted items out of every store.
- Vectors of the passages, made by the model that K10 chooses for an area. Every kind of work has its own workers, so that what one waits for does not hold up the others.
- At its start the unit carries out the deletions that a restored database has lost, before it takes anything in.
- A connector learns which source is its own (`getOwnSource`) and which items K09 has of it (`listItems`); the answer to new rights names the version of the content.
- The deletion of an item ends the statements that rest on it, each with a proof and an event.
- Statements get into both indexes, by workers of their own, and leave them when they end.
- The unit follows the changes of the models in K10 and of their admissions in K04. Items whose vectors were refused get their next turn with such a change and not a day later, and the measurement `work.refused` counts them.
- Once a day the unit compares both indexes with the metadata, and removes the texts of items and statements that are not there any more. It begins with the first start of this release. The log line `texts of an index belong to nothing and are removed` and the measurement `mycelvion.k09.index.strays` say how much it was.

### Fixed

- The removal of a deleted item waits for every attempt that can still write its text to an index. It did not when the work had been ordered again during the attempt, was taken on while the deletion was under way, or had just failed; then the text could stay in an index, where nobody finds it. **For operators:** stop every `k09-ingest` of the release before, before the new one starts, because the old one does not know the new times. The comparison of the indexes removes the texts that stayed before.
- After a restore, deletions from before a loss in the evidence chain are carried out again. The unit read only the epoch after the loss, and logged that no deletion is missing.
