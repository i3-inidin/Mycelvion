# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Contracts with operations, caller classes, consumers and events, read from the generated files.
- Checks of parameters, requests, answers and events that name the faulty fields.
- Consumers per operation, the events of streams, and the types of the evidence chain with their writers and fields.
- Consumers of events.
- `ReadForm`: a form whose schema arrives while the program runs, such as one in the definition of a workflow or the parameters of a tool. A reference to another document is refused, so that nobody can make a unit read a file or an address.
- Package `sample`: messages that match a contract, for tests.
- Exact types of the evidence chain: their writers are names of units, and no other unit of the component may write them.
- A type of evidence has versions: `EvidenceVersion` finds the one that this release writes, the next one, or in a file of earlier releases an old one, and `NewestVersion` says how far the contract goes. `EvidenceType` stays the version that this release writes.

### Changed

- The name of a component in a list of consumers or writers no longer means the units that people outside the organisation reach (`k01-front`, `k01-voice`, voice adapters). A list names them itself.

### Security

- `golang.org/x/text` 0.45.0: 0.14.0 could be made to loop for ever or to stop with crafted input (CVE-2026-56852, CVE-2026-56851). Neither function is called here.
- Multipart bodies: their parts are checked as the fields of the request, read and written.
- `Form`: a schema that belongs to a program and not to a contract, such as the form in which a model has to answer.
- A file in an answer can be empty.
- `Contract.Derive`: the operations of another component that a component passes on.
- `Operation.Public`: what a contract gives to everybody, without any proof.
