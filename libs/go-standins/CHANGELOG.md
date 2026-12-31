# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- `Teach` gives a model of `models` a skill of its own for documents.
- `models` gives scores for documents over `/rerank`.
- `models` also speaks the interfaces of Anthropic and of AWS Bedrock.
- `models`, a provider of models with the interface of OpenAI that can also refuse, hesitate, fall silent and break off, and `site`, its address in a Go test. Both were part of the tests of `k10-adapter`.
