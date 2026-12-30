# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Contracts `k21.incidents.v1` 0.3 (one incident with its signals, revalidation asked for by a person, obligations) and `k21.report.v1` 0.2 (events of an incident; signals are events of the component that noticed them).
- Configuration of the installation, contract `k21.configuration.v1` 0.1: rules, which take the place of those of the product, and the times until when something has to be done.
- Rules in force: every new or changed rule gets a version, which counts only with its proof in the evidence chain. Administrators and auditors read the rules; administrators propose further ones, which watch until the configuration has them. Nothing follows from them yet, because no signals come in yet.
