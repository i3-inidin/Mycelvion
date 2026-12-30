# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Writer for the evidence chain that checks every entry against the catalogue first.
- Follower of the halt state with stream, polling and a limit of 30 seconds.
- Stand-ins for K13 and K14 in tests.
- Signatures, verification keys and data keys of K18.
- Tokens for calls to the next component, and the cut-off list for tokens of callers.
- Access decisions of K03.
- `trust.Connect`, which makes these connections from the settings of a unit.
- Stand-ins for K02, K03 and K18, and a way to run a unit against all of them.
- `Kernel.Guarded`: the settings of a server whose callers, halts and refusals the trust kernel decides.
- Package `contracttest`: a check of every contract a unit provides, for the tests of each component.
- Stand-in for the collector of K15; `contracttest` checks that a unit reports to it and names nobody.
- Decisions about many resources with a data class and the marks of an agent session, which only the session proxy of K06 may send.

### Fixed

- Every unit of K02 and K14 can name the person of an entry, not only the one with the name of the component.
- The stand-ins for K13 and K18 say whether they work, for components that watch them.
