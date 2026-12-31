# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- The contracts for test sets, runs, results and targets.
- The rules by which answers are judged, the numbers that come of them, and what counts as a regression.
- Questions to K05 for a test person: a conversation, the answer as a stream with the times until its first claim and its end, and the deletion of the conversation. K02 has no tokens for test people yet, so in an installation every question ends with `k15.unavailable.not_built`.
- A look for gaps in the evidence chain: an entry counts only when an inclusion proof leads to a checkpoint with both signatures.
- The configuration of an installation, and the course of a run: every night, after an update and by hand, one at a time.
- Runs take place. The unit has a database of its own, which keeps them for 13 months, and ends runs that were interrupted. What has got worse goes out as `k15.quality.regression`. As long as K02 has no tokens for test people, every run fails.
- The operations of `k15.quality.v1`: the runs of an area, one run with what went wrong, a run started by hand, and the pilot targets with their last values.
- Measurements of how the last completed run of every test set went, for alerts and a dashboard.

### Fixed

- A checkpoint by a key newer than those in memory was an unusable answer of K13 for up to a minute. Now the runner reads the keys again first. This is only about reading such a checkpoint; after an emergency rotation K13 makes no new checkpoints yet (K13 LLD, L13-8).
