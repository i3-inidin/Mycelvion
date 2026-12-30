# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- A `delta` without text while a model writes a tool call, so that the gateway can tell a long one from a provider that is silent.
- Calls for text and vectors to hosts on the operator's list and to model servers of the installation, for the families `openai-compatible` and `mistral`.
- Credentials from K18, read once and given up when K18 reports a change.
- The unit as a hull: identity, contracts, halts, evidence and events.
