# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- `mycelvion-installer audiences`: writes for which components each unit gets access tokens, for the configuration of K02, or says what is missing in such a configuration or too much.
- `mycelvion-installer prepare`: makes the databases with their logins and passwords and the streams and consumers that the units need, and says for each one whether it was made, is right or is different. It names those that no unit needs, and asks whether the servers answer before it uses the credential. It says whether the event transport works with the rights of this release.
- `mycelvion-installer transport`: writes the configuration of the server of the event transport with the rights of each unit, or says how the one that is there differs.
- `mycelvion-installer readiness`: every item of the installation guide with what was found out about it, as text and as a document (`k18.readiness.v1`).
- R-01: every unit proves its name at each of its addresses and says whether it is ready, and if not, for which other components it waits.
- R-12 to R-14, R-17 and R-18: what people have confirmed.
- Every item that has not passed says what somebody has to do, and in which steps of the installation guide (`k18.readiness.v1` 0.2).
