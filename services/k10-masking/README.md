# k10-masking

## Purpose

Finds personal data in the texts of model calls, so that [k10-gateway](../k10-gateway/README.md) can replace it before a text goes to a provider that must not have it ([K10 LLD](../../docs/components/K10-model-gateway/lld.md) 4).

This is a program that is not ours: the [Presidio](https://github.com/data-privacy-stack/presidio) analyzer, licence MIT, with the language model `en_core_web_lg` of spaCy, licence MIT. `unit.json` says how it runs, `files/analyzer.yaml` what it looks for. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k10-masking`.

**It lowers the risk and proves nothing.** Patterns and a language model recognise personal data, and both can overlook some: a rare name, a number without its name, a hint that only a reader understands. The tests ask for at least 95 percent of every kind, which leaves up to five in a hundred. So a mask never allows a model anything: what a model may get is decided before, by the data class of the call. If a text must not leave the installation, its data class says so, not this program.

## Limits

| Limit | Value |
|---|---|
| Size | The image has 517 MB compressed |
| Memory | About 1 GB for one worker with its language model, an estimate that nobody has measured. The container may use 2 GB |
| Language | English. In a text of another language it finds only what has a pattern: numbers, e-mail and postal addresses, names after `Herr` or `Frau` |
| Requests at a time | One; the others wait. Every further worker (`WORKERS`) needs as much memory as the first |
| Length of a text | 1,000,000 characters. The gateway sends pieces of at most 50,000 bytes |
| Addresses | Streets in English, German and Estonian, and any street with number, postcode and city |
| Numbers of identity documents | With their name before them, in English or German. A number alone says nobody whose it is, and the program cannot tell it from an order number |

Cities, companies and dates alone count as no personal data.

## Not built yet

- **German.** The published image has no language model for it, and the network of the program leads nowhere. It takes an image of our own: this one with the model `de_core_news_lg` (MIT) in it. Then `files/analyzer.yaml` gets `de` in `supported_languages` and in `models`. Until then the gateway refuses calls that need a mask, unless the operator says that all texts are English (`masking.languages` in the configuration `k10.configuration.v1`).
- Patterns of single areas, e.g. for customer numbers.

## Before a new version

1. Read the release notes of Presidio for changes to the configuration file and to the answers of `/analyze` and `/supportedentities`.
2. Set version and digest in `unit.json`. The tests of `k10-gateway` start the program as it is described here and measure what it finds; the texts are in `services/k10-gateway/src/adapters/presidio/testdata/`.
3. The platform run in CI starts the program behind its companion.

A new pattern comes with a text that it is for. A pattern that finds too much spoils answers: the texts without a mark in the test set must stay as they are.

## Security notes

- The program sees texts with personal data in the clear. It keeps nothing: it has no volume, and its errors go only to the gateway, which logs their status but not their words.
- Only the gateway is let in, by its certificate, and the network of the program leads only to its companion.
- The recogniser for e-mail addresses of Presidio is not used. It asks the internet for the list of public domains, and leaves out addresses with the domain of a company network.
- The program runs without root and without privileges, with a file system it cannot write to except `/tmp`.
