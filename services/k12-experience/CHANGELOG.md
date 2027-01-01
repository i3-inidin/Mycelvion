# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Rules of run records: which component can send which origin, and how many parts are signals to learn from.
- Run records and feedback in a database, in which people are only keyed hashes; the keys hold for one area and one
  year and are sealed in K18.
- Operations `recordRun` and `addFeedback`, each proven in the evidence chain before it is kept.
- Personal store: a person lists, adds, changes and deletes what the assistant shall remember. Every entry is sealed
  with a key that only the token of the person opens.
- Operation `recall`: what a person has said applies to a run, the entries for the customer first. The answer names
  every level that could not be looked up, so that a store that stays closed never looks like an empty one.
- What K09 has deleted goes from the run records, with the statements that became invalid with it: at once with the
  events of K09, and every night with its deletion log.
- Operation `runsReport`: how runs ended, which sources they used and what people said, for the area as a whole. No
  figure stands for fewer than five people.
- Requests of people from K17: a person gets their run records with operation `exportRuns`, and an erasure takes the
  personal store and everything in the run records that leads to the person.
- End of retention: every night run records older than 13 months go, and the personal stores of people who left 30 days
  before. A legal hold keeps both, and so does a K17 that does not answer.

### Fixed

- An old event of K02 that somebody has left, which came again after their return, ended their personal store 30 days
  later. K02 is asked now right before a store is destroyed. Setting `FACTS_ADDRESS`.
- Whoever had kept something between the erasure of their store and the destruction of their ring could never use a
  personal store again. A store whose ring is destroyed goes now, and the next entry begins a new one.
- Whoever had left without K12 having heard of it, e.g. because of a restore, kept their personal store for ever. Once
  a week K02 is asked about everybody with a store. The new notice `unknown people` says how many people K02 does not know.
- A note that somebody will have left only in the future, because the clock of K02 was ahead, hid them from the weekly
  comparison, and their store stayed. The comparison sets such a note to now. When K02 itself names a time that has
  not come yet, nothing is destroyed, and `unknown people` counts the person.
- A personal store could end earlier than 30 days after its person had left when the clock of K02 was behind. K12 keeps
  the time at which it has heard it now, and the store stays for 30 days after that as well. For whoever is noted
  already, the 30 days begin with the update.
- The personal store of somebody who had left was gone as soon as K18 had accepted the end of their ring. If K18 was
  put back to an older backup before the evidence chain had that, the ring worked again, nobody asked to destroy it,
  and older backups of this unit could be opened with it. The store stays now until the certificate of K18 names its
  entry in the chain, and K12 asks again every ten minutes. Each repeat belongs to the same run: until now K13 refused
  the proof of a second attempt, so a store whose end had failed once stayed for good. It also stays when a restore of
  K18 has lost the ring or the newest version of its key, because a later backup can bring it back. The new notice
  `lost rings` says for how many stores that is so.
- When run records could not be deleted after that had been proven, K13 refused the proof of the next attempt, so they
  stayed. That was so at the end of retention, after a deletion in K09 and in an erasure. The entry now belongs to a run
  that is the same at every attempt. A step that was proven before this update and did not succeed is proven once more.
- Feedback whose first attempt had failed after its proof was refused for good when it was sent again in another run. Its
  entry now belongs to the run that is rated.
