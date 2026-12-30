# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- `k19.action-token.v1` 0.4: a token is issued for the signed decision of K11; everything after that needs no access token; verifiers can list the epoch and the revoked tokens.
- `k19.events.v1` 0.2: revoked tokens are listed one by one, with the reason.
- The check of K11's signed decision: signature, age, and whether it is about the call and about the question to K03.
