# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- The contracts for test sets, runs, results and targets.
- The rules by which answers are judged, the numbers that come of them, and what counts as a regression. No operation uses them yet.
- Questions to K05 for a test person: a conversation, the answer as a stream with the times until its first claim and its end, and the deletion of the conversation. K02 has no tokens for test people yet, so in an installation every question ends with `k15.unavailable.not_built`.
- A look for gaps in the evidence chain: an entry counts only when an inclusion proof leads to a checkpoint with both signatures.
- The configuration of an installation, and the course of a run: every night, after an update and by hand, one at a time. Nothing starts them yet.
