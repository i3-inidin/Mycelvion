# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Conversations: begin, list, read and delete. Questions and answers are kept sealed with a data key for each conversation.
- The plan of a question with a small model of K10, the search for its evidence in K09, and an answer whose every claim is checked against its passages. No operation uses them yet.
- The end of conversations: at the wish of the person or after 30 days without a question, never against a legal hold, never without evidence, and again after a restore.
