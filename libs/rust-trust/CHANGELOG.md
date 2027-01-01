# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Evidence is written to K13 and counts only when K13 has confirmed it.
- `evidence::Reader` finds the entries of a type that a component has written itself, over all epochs of the chain, and says which unit has written each. It ends at an entry of an exact type that somebody else has written (`evidence::Foreign`). The stand-in of K13 answers it, can begin a new epoch and keeps forged entries (`Chain::forge`).
- Follower of K14's halt state, which decides from memory whether a call may start, and which lists what is halted in a scope.
- Follower of K02's list of revocations.
- Verification keys of K18, read again after one minute and used for at most five.
- `Keys::since`: newer keys for a signature by a key that a component does not know yet. All calls together cause ten looks in a second at most.
- Data keys of K18: sealed data that belongs to its place, and an index that finds sealed values. An open key works for at most five minutes.
- Connections of a unit with the trust kernel, made from its settings. The conditions of readiness name the component that is missing (K02, K14).
- `local_kernel`, stand-ins of K02, K13, K14 and K18 for tests.
- `evidence::Reader` gives back nothing when an entry has a version of its type that this release does not know. The reason is `evidence::Foreign`, as for an entry by a wrong unit.
- `evidence::Reader` reads the next version of a type, which the catalogue names one release before anybody writes it. The stand-in for K13 takes it too.

### Changed

- A component without a current list of revocations asks K02 every two seconds for one, and not only every ten.
- Nobody whose keys still count waits for K18 while somebody else asks it.
