# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- People switch a feature on in two deliberate steps, or three with a second person (`ACTIVATION_PEOPLE`).
- People with the right see the features of their area with their history, and switch them off with a reason.
- The state of the switches: components read it, the evidence chain decides it, a release brings its features with it, off in every area.
- The unit with identity, contracts, halts, evidence and events.

### Fixed

- After the evidence chain has lost entries and begun a new epoch, features can be switched again. K18 took a new entry for one that it knew when both had the same number, so a feature stayed on. **No installation has run the versions before in a new epoch, so nothing is done about entries that they would have skipped there.** It would matter: the first comparison looks back an hour, and a skipped `activated` could take effect late, with the highest state version, and switch a feature on that was switched off since.
- A change that the evidence chain has kept takes effect also when the chain has lost other entries and begun a new epoch before the next comparison, and after a restore.
- An activation that comes to light after the feature was switched off switches it on no more.
