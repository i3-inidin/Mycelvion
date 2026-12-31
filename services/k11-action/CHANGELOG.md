# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Errors of its own, callers per operation, and the exact forms of declarations, referrals and rules (`k11.action.v1` 0.8).
- The configuration of an installation: its domains, its tools with their adapters and guardians, and its targets (`k11.configuration.v1` 0.1). The unit does not read it yet.
- The types of actions and the normal form of parameters with its hashes, checked against the corpus K20 passes too. No operation uses them yet.
- Detectors for account numbers in five forms, recipients outside the organisation, amounts of money and personal data, checked against a corpus for K20 as well. No operation uses them yet.
- The check of a rule document: what its module in Rego may define, read and call, and its tests (`k11.rulebook.v1` 0.2). No operation uses it yet.
- The combination of the rules in force into one decision, and five rules of the product: about account numbers, open invoices, recipients outside, large payments and repeated attempts. No operation uses them yet.
- The rules for the attempts of a plan step and for referrals: an attempt gets one action token at most, a second one follows only a first one that did nothing or whose tool does the same request only once, and a confirmation is about exactly one action. No operation uses them yet.
- The decision about a declaration in its fixed order: validation, K03, K16, rulebook, person, K19. The first one that says no ends it, and whoever cannot answer leaves it open and nothing allowed. No operation uses it yet.
- The database for attempts, declarations and referrals, with the events `k11.referral.changed` and `k11.content.rejected`. The unit does not open it yet.
- A declaration can be withdrawn. Attempts and referrals end with their time and are proven, and everything is deleted after 30 days. No operation uses it yet.
- The questions to K04, K16 and K19, the decision that K11 signs for K19, and the entries about declarations and decisions, with stand-ins for all three components. No operation uses them yet.

### Changed

- Every type of action counts in a limit of K16; `payment.approve` had none (`k11.action-types.v1` 0.6).
