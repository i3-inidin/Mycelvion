# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Rules of budgets: exact amounts, periods by the calendar of the installation, which budgets apply to a call and
  whether it fits.
- Reservations in a database: room in every budget that applies, commit, release and expiry, without overspending when
  many calls come at the same time. No operation uses them yet.
