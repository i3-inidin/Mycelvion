# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Comparison of refused and failed requests with the same hour of the last seven days, for agents, tools, types of actions and components; the event `k15.anomaly`.
- Number of log lines and steps from which the collector had to take something away, per unit (`k15.telemetry.v1` 0.19).
