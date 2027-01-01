# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- `k19.action-token.v1` 0.4: a token is issued for the signed decision of K11; everything after that needs no access token; verifiers can list the epoch and the revoked tokens.
- `k19.events.v1` 0.2: revoked tokens are listed one by one, with the reason.
- The rules of the service, without any operation yet: the check of K11's signed decision, the content and the lifetime of a token, one token per attempt, one use, and what a revocation ends.
- The ledger in PostgreSQL that applies these rules to locked rows, so that they also hold with several instances.
- Revocations in the ledger: they end open tokens and reach every request that is under way.
- Epochs: the ledger is compared with the evidence chain, and after a loss a new epoch ends every token from before it.
- `issue`: a token for a decision of K11, once K03, K16, the ledger, K13 and K18 agree. The same request gets the same token again.
- `consume`: a token is used up once, right before the execution, and only counts when K13 has confirmed that. Refusals are proven too.
- `getTokenState`, `revoke`, `revokeBulk` and `listRevocations`, also during a halt. Entries and events about revoked tokens wait in the outbox and follow when K13 or the event transport is back.
- No operation answers before the ledger is compared with the evidence chain.
- Tokens end when K02 announces the end of a delegation, a runtime, a plan or an identity, or K18 that of a key. After a restore that K18 announces, a new epoch begins.
- Tokens are deleted a day after their end, revocations after an hour.

### Changed

- `k19.action-token.v1` 0.4.1: a halt names a tool without its version. The unit no longer looks for a halt of one version, which `k14.halt.v1` could never name.

### Fixed

- After a restore in which the evidence chain has lost entries too, the unit begins a new epoch. Before, ledger and chain came from the same backup and fitted together, so a token that was used or revoked after the backup counted again until its end. The ledger keeps the epoch of the chain for that (migration `0003`).
- After an emergency rotation of the key of K11, K19 refused decisions by the new key for up to a minute. Now it reads the keys again first, and halts when K18 does not answer.
- The comparison with the evidence chain also finds tokens from before a loss there. The unit read only the epoch after the loss.
- An entry that waits for K13 during an update of the unit is sent with the version of its type with which it was made. Before, it got the number of the new version, whose fields it does not have.
