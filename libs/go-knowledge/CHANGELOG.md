# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Model of sources and knowledge spaces with the rules for data classes, age of rights, readers, trust and state.
- Model of items: objects with revisions, readers and deletions.
- Package `records`: the schema of the metadata, with sources, knowledge spaces, the reports of connectors, items, deletions and the work that waits for them.
- Package `journal`: events of the knowledge layer that belong to a change.
- Package `originals`: originals in an S3-compatible store, sealed with a data key per revision.
- Package `program`: requests to programs that are not ours, and a watch over them.
- Package `deletion`: deletes an object with its number, its proof and its event.
- `HasText`: which formats have text that K09 can read.
- Passages, derivatives with their inputs, and work that waits, fails or is given up, with their tables and queries in `records`.
- Package `fulltext`: passages in OpenSearch.
- Look-up of what an index found: passages, their objects and the rights somebody read last.
- Package `vectors`: passages with their vectors in Qdrant. A generation of the indexes has one embedding model, which `records` keeps.
- Package `embedding`: vectors of texts from the model gateway K10.
- `fulltext` returns the entries of several passages at once.
- `records` lists what K09 has of a source, page by page, and keeps how many items a connector left out.
- `Source.AsksLive`: only sources of some standards can be asked in the name of a person.
- `records` returns the deletions after a number and those of given objects, with the statements that became invalid, and the number of the last one without waiting for a change.
- Statements with their sources, relations and reviews, their table in `records`, and package `statement`, which changes them with proof and event.
- `records.HoldItems` makes a change the only one of several items.
- `records` finds what belongs to a person and the proofs of what was erased for a request, and takes part in a transaction that a library has begun (`Within`).
- Statements are entries of both indexes, found by their knowledge space; new work (`Publish`) puts them there, and one that has ended leaves them. An index that an earlier version has created learns the new member of its entries.
- `records` keeps whether the choice of models has changed, and gives work that no model was allowed to do its turn then. `Pending` counts that work apart.
- `records` says how much work is left for one area and what was given up there, and orders such work again. Work that was given up for an earlier revision of an item goes with the order for the next one.
- `Statement.TrustOf`: a statement of a model is only as trustworthy as the least trusted of its sources. `Mark` has what that needs.
- `Standing` and `records.Standings`: whether objects and statements can still be cited.
- `Selection` and `records.NewestStatements`: the IDs of the statements of an area from the newest on, page by page.
- The replay deletes nothing when somebody other than the two units of K09 has written a deletion into the evidence chain.
- `records.Concerned`: to whom something belongs that goes with an object. A deletion names the decision of K17 (`Cause`), also when it is proven again.

### Changed

- An item keeps its sensitivity label instead of a data class. The class follows from the source and the catalogue of the moment, so a change of them applies to every item at once.
- Every kind of work is taken on its own, so that what one of them waits for holds up no other. Vectors do not count for the bound of the backlog.
- A deletion names the derivatives that are invalid with it, in its proof and with an event for each. The statements among them end with a proof and an event of their own.
- `deletion` deletes several objects at once, all or none.
- `deletion.Attach` closes a unit at its start until the database has every deletion that the evidence chain knows.
- A deletion of an object that a restored database does not know orders its removal from all indexes.
- An answer of a program that is too large counts as a wrong answer, not as a missing program.
- The store for originals that Mycelvion brings along needs no access key in the settings.
- `deletion.Service.Delete` takes a `Cause` instead of a reason and a request.
- Both indexes name the objects that they hold something of (`Objects`), and `records` finds those among them that belong to nothing and orders their removal.

### Fixed

- The removal of a deleted item waits for every attempt that can still write its text to an index. It did not when the work had been ordered again during the attempt, was taken on while the deletion was under way, or had just failed; then the text could stay in an index, where nobody finds it.
- A mail counts as external also when its media type has parameters.
- After a restore, deletions from before a loss in the evidence chain are carried out again. The units read only the epoch after the loss, and logged that no deletion is missing.
- A replay of deletions that breaks off begins at the same place again, also after another start. A deletion that was only proven could be left out before.
