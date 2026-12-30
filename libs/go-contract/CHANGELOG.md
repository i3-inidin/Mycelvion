# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Contracts with operations, caller classes, consumers and events, read from the generated files.
- Checks of parameters, requests, answers and events that name the faulty fields.
- Consumers per operation, the events of streams, and the types of the evidence chain with their writers and fields.
- Consumers of events.
- Package `sample`: messages that match a contract, for tests.
- Multipart bodies: their parts are checked as the fields of the request, read and written.
- A file in an answer can be empty.
