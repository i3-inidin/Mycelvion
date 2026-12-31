# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Sources and knowledge spaces: set up, change, stop, start and list them, with the right of K03, proof and event.
- Questions by words, answered with passages that K03 allows and the evidence chain has; passages and originals for citations.
- Questions by meaning: the vectors are searched together with the words, and both lists become one. The answer says when one of the two is missing.
- Administrators see how many items of a source its connector could not deliver.
- The deletions after a number, for K05, K12 and K17. Each names the statements that became invalid with it.
- At its start the unit carries out the erasures that a restored database has lost, before it answers anything.
- K03 learns the knowledge space of a document, so that a delegation for one space covers its documents.
- Erasures that K17 has decided about: all objects of a request or none, each with its number, its proof and its events.
- Statements: people write what the passages of a knowledge space say, a second person reviews or rejects it, and a new one takes the place of an old one.
- An erasure ends the statements that rest on the erased objects, and takes their texts away.
- A piece of evidence names its source, not only the standard of it.
- Requests of people from K17: a person gets a list of what belongs to them and the statements they had a part in; an erasure deletes their objects in every area with proof. K09 says every time that it cannot look for them in objects of others.
- Questions find statements as well, with their status, validity, relations and the second person who has decided about them. `min_status` leaves out what is worth less, and `getPassage` returns a cited statement with the status that it has now.
- Whether objects and statements can still be cited, for holders of answers and entries that rest on them.
- The list of statements: the newest first, or those with some words. Neither its pages nor its time tell that something is left out.
- K17 learns whose data an erasure takes (`listAffected`), and every deletion that it orders names the entry about its decision.
- Administrators see how the indexes of their area are, what work is left for them and what was given up and why, and order that again.

### Changed

- The answer to a data request no longer says that K09 erases single objects of others on demand, which no decision can reach yet. It says that they are deleted in their source, and for a rectification that earlier versions stay for citations.
- A statement that a question finds names its relations into every knowledge space that the person can reach, not only into those of the question.
- The data class of an item follows from its label, its source and the catalogue at the moment of the question.
- A source with a standard that nobody can ask live no longer counts as one that did not answer.
- The reason of a denial is only in the log, no longer in the answer.

### Fixed

- A question no longer waits for deletions that are under way, nor for other questions.
- After a restore, deletions from before a loss in the evidence chain are carried out again. The unit read only the epoch after the loss, and logged that no deletion is missing.
