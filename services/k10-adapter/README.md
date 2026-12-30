# k10-adapter

## Purpose

Carries decided calls to the providers of models and holds their credentials. Design: [HLD](../../docs/components/K10-model-gateway/hld.md), [LLD](../../docs/components/K10-model-gateway/lld.md) 1.1 and 1.2.

The gateway `k10-gateway` has decided everything before: which model gets the call, that it may have the data, and what it may cost. This unit turns the call into the interface of the provider and the answer back. It keeps nothing, tries nothing twice and never chooses another model.

| Family | State |
|---|---|
| `openai-compatible`, `mistral` | Text as a stream, tool calls, answers by schema, embeddings |
| `anthropic`, `gemini`, `bedrock` | `k10.unavailable.not_built` |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k10.provider.v1` | 0.2 | provided, for `k10` only |
| `k18.secrets.v1` | 0.1 | called: credentials of the providers |
| `k18.events.v1` | 0.5 | watched: a credential has changed |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K13, K14 and K18.

## Test

`go test ./...` in this directory, in CI. The library [go-standins](../../libs/go-standins/README.md) plays the provider: a host outside of the installation with a certificate of its own, and an interface that answers the same question always in the same way and can also refuse, hesitate, fall silent and break off. No real provider is ever called. One test needs Docker for the event transport.

## Configuration

In addition to the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K10_PROVIDER_HOSTS` | none | Hosts of providers to which calls may go, separated by commas, each with its port if that is not 443. No patterns. Without a host only model servers of the installation can be called |
| `MYCELVION_K10_PROVIDER_ANCHORS_FILE` | – | Certificates in PEM form of the authorities that count for these hosts; needed as soon as there is a host. Those of the operating system never count |

## Operations

- **A provider needs three things:** its host in the setting above and in the rules of the network, its credential in K18 under `secret/k10-adapter/<name>`, and its entry in the catalogue of the gateway, which names both.
- **Certificates of providers** have to be post-quantum (LLD 11, Deviations). In front of a provider without one the operator puts a TLS proxy that checks the certificate of the provider and shows one with ML-DSA for the same host name.
- **A new credential** goes into K18. The unit uses it as soon as K18 has said so, at the latest after an hour.
- One log line per call. A refusal names the host, the status and, if the provider gives them, the kind and the field, never a text of the provider.
- `mycelvion.k10.providers.duration` has the calls by provider, operation and code.
- 256 calls at a time; further ones get `k10.unavailable.overloaded`.
- A halt ends running calls within two seconds.

## Security notes

- Only this unit has a way out of the installation and the credentials of the providers. It has no database.
- A call to a host that is not on the list is refused and recorded, before a credential is read.
- A redirect is not followed. TLS 1.3 with X25519MLKEM768 only.
- Credentials are only in memory and go only into the header of the provider they belong to.
- The provider gets the text and the settings of a call and nothing that says who asks.
