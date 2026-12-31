# k10-masking

## Purpose

Finds personal data in the texts of model calls, so that [k10-gateway](../k10-gateway/README.md) can replace it before a text goes to a provider that must not have it ([K10 LLD](../../docs/components/K10-model-gateway/lld.md) 4).

This is a program that is not ours: the [Presidio](https://github.com/data-privacy-stack/presidio) analyzer, licence MIT, with the language model `en_core_web_lg` of spaCy, licence MIT. `unit.json` says how it runs, `files/analyzer.yaml` what it looks for. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k10-masking`.

**It lowers the risk and proves nothing.** Patterns and a language model recognise personal data, and both can overlook some: a rare name, a number without its name, a hint that only a reader understands. The tests ask for at least 95 percent of every kind in invented sentences, and that is an easy test: the makers of the language model found 93 percent of the persons in texts of their own. So a mask never allows a model anything: what a model may get is decided before, by the data class of the call. If a text must not leave the installation, its data class says so, not this program.

## Limits

| Limit | Value |
|---|---|
| Size | The image has 517 MB compressed |
| Memory | One worker holds 770 MB with its language model, and needs up to 950 MB while it reads the longest text (measured in CI). The container may use 1,280 MB; a test fails if the worker holds more than three quarters of that |
| Time | About 35,000 bytes per second in CI: 60 ms for 2,000 bytes, 1.5 s for 50,000. Every language in the configuration of the installation is a search of its own |
| Language | English. In German texts it finds reliably only what has a pattern: numbers, e-mail and postal addresses, names after `Herr` or `Frau` |
| Requests at a time | One; the others wait. Every further worker (`WORKERS`) needs as much memory as the first |
| Length of a request | 1,000,000 characters for a text. The gateway sends at most 50,000 bytes at a time: a request four times as long broke off with this limit of memory, and the others would wait for seconds |
| Addresses | Streets in English, German and Estonian, and any street with number, postcode and city |
| Numbers of identity documents | With their name before them, in English or German. A number alone says nobody whose it is, and the program cannot tell it from an order number |

Cities, companies and dates alone count as no personal data. Numbers that only one installation has, e.g. those of its customers, are not looked for here but by the gateway, which has their patterns from the operator (`masking.patterns` in `k10.configuration.v1`).

## Not built yet

**German.** The published image has no language model for it, and the network of the program leads nowhere, so a model has to come with the installation: in an image of our own, or as files beside the program (`model_name` can be a path). Until then the gateway refuses calls that need a mask, unless the operator says that all texts are English (`masking.languages` in the configuration `k10.configuration.v1`).

Which model, was measured in CI on 31 Dec 2026 with the test sets for English (35 names) and German (37 names). All models are those of spaCy 3.8, licence MIT:

| Models | Memory held | English: names found, other words taken for names | German: the same |
|---|---|---|---|
| `en_core_web_lg` and `de_core_news_lg` | 1,590 MB | 35, 0 | 36, 0 |
| `en_core_web_md` and `de_core_news_md` | 660 MB | 35, 0 | 36, 2 |
| `en_core_web_sm` and `de_core_news_sm` | 280 MB | 33, 0 | 37, 4 |
| `xx_ent_wiki_sm`, one model for several languages | 380 MB | 35, 2 | 37, 2 |

These are the numbers if each text is read by the model of its language. The model of the other language does harm: `en_core_web_lg` takes 39 words and phrases in the German texts for names, such as `Freitag` or `Rufen Sie`. One model for several languages avoids that and reads every text only once, so it is the proposal (K10 LLD, L10-6). None of them was made for Estonian; that needs a test set of its own.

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
