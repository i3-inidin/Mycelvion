# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Rules of budgets: exact amounts, periods by the calendar of the installation, which budgets apply to a call and
  whether it fits.
- Reservations in a database: room in every budget that applies, commit, release and expiry, without overspending when
  many calls come at the same time.
- Operations `reserve`, `getReservation`, `commit` and `release`; events about thresholds, exhausted budgets and new
  periods; the entry `k16.budget` when a budget is exhausted.
- Settings for the time zone, the address of K02's directory and the number of people behind a figure.
- Operation `checkLimits`: an action gets room in all limits that it names or in none, with the entry `k16.limit` before
  the answer.
- Administration of budgets and limits: list, create, change and delete, with the rights `cost.read` and `cost.manage`
  of K03 and the entries `k16.budget` and `k16.limit-definition`; one's own budgets and what one has used of them.
- Measurement `budgets.used` for K15: how much of the budgets of the areas is used in the running period.
- Operation `usageReport`: costs by area, group, task type, model, agent or day, or as a FOCUS export, without a row that
  has too few people behind it.
- Requests of people that K17 sends: `exportUsage` hands over their usage records, and an erasure takes everything that
  names them. Records that are too old are deleted, unless a legal hold keeps them.

### Fixed

- An entry that waits for K13 during an update of the unit is sent with the version of its type with which it was made. Before, it got the number of the new version, whose fields it does not have.
