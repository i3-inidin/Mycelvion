# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Changed

- Credentials come from the unit `k18-secrets` (`MYCELVION_K10_K18_SECRETS_ADDRESS`), through the library go-secrets.
- The operator names the hosts of providers in one document of the contract `k10.configuration.v1`, each with a trust anchor of its own. It takes the place of the settings `MYCELVION_K10_PROVIDER_HOSTS` and `MYCELVION_K10_PROVIDER_ANCHORS_FILE`.

### Fixed

- A number of tokens that a provider leaves out is unknown and no longer zero; the gateway then estimates.

### Added

- `rerankAt`: scores for documents, over the interface `/rerank` of model servers.
- The families `anthropic` and `bedrock`.
- A `delta` without text while a model writes a tool call, so that the gateway can tell a long one from a provider that is silent.
- Calls for text and vectors to hosts on the operator's list and to model servers of the installation, for the families `openai-compatible` and `mistral`.
- Credentials from K18, read once and given up when K18 reports a change.
- The unit as a hull: identity, contracts, halts, evidence and events.
