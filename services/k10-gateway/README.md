# k10-gateway

## Purpose

Sends every model call to a model that is allowed for its data class, within the budget. Design: [HLD](../../docs/components/K10-model-gateway/hld.md), [LLD](../../docs/components/K10-model-gateway/lld.md).

Built so far are the catalogue (providers, models with their quality results, and the routing rules of the areas), the choice of the models for a call, and the calls for text (`generate`, also as a stream), vectors (`embed`) and scores (`rerank`: how well documents answer a query) with budget, circuit breakers and evidence. A call of an agent is a step of its task plan: K10 uses the token once and writes what became of the step. A model that must not have personal data gets placeholders in their place, and the caller gets an answer with the values put back. What is missing is listed in section 11 of the LLD.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k10.model.v1` | 0.7 | provided: the catalogue under `/v1/admin`, `recordQuality`, `listUsableModels`, `generate`, `embed`, `rerank` and `health`; `transcribe` and `speak` answer `k10.unavailable.not_built` |
| `k10.configuration.v1` | 0.3 | read at the start |
| `k10.events.v1` | 0.4 | published: `k10.provider.changed`, `k10.provider.state`, `k10.model.changed`, `k10.model.quality`, `k10.rules.changed`; `k10.step.refused` not yet |
| `k03.decision.v1` | 0.6 | called for the rights `model.manage` and `model.use`, with [go-trust](../../libs/go-trust/README.md) |
| `k04.registry.v1` | 0.11 | called: `checkAdmission` for models |
| `k04.events.v1` | 0.3 | watched: changes of admissions and entries, which end kept answers early |
| `k02.identity.v1` | 0.22 | called: `getFacts` for the groups of a person, if an area has rules for groups |
| `k10.provider.v1` | 0.3 | called: `generateAt`, `embedAt` and `rerankAt` of [k10-adapter](../k10-adapter/README.md), the only unit that reaches providers |
| `k16.budget.v1` | 0.3 | called: `reserve`, `commit`, `release` |
| – | – | called: the interface of the Presidio analyzer, [k10-masking](../k10-masking/README.md), a program that is not ours |
| `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K04, K13, K14, K16, `k10-adapter`, `k10-masking`, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, NATS and the Presidio analyzer in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md); those of K04 and of the facts of K02 are in `src/neighbours_test.go`, those of K16 and `k10-adapter` in `src/providers_test.go`. No provider is ever called.

How much personal data the analyzer finds is measured in `src/adapters/presidio` with the texts in `testdata/`: at least 95 percent of every kind have to be found.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K10_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K10_K04_ADDRESS` | – | https address of K04 |
| `MYCELVION_K10_FACTS_ADDRESS` | that of K02 | https address where K02 answers for its directory, if that runs apart |
| `MYCELVION_K10_K16_ADDRESS` | – | https address of K16 |
| `MYCELVION_K10_K10_ADAPTER_ADDRESS` | – | https address of `k10-adapter` |
| `MYCELVION_K10_K10_MASKING_ADDRESS` | – | https address of `k10-masking` |
| `MYCELVION_K10_CONFIGURATION_FILE` | – | File with the configuration of the installation |

The configuration is a JSON document of the contract [`k10.configuration.v1`](../../contracts/k10-configuration.schema.yaml), the same that `k10-adapter` reads. The gateway takes two things from it, and `{}` is a configuration:

- `masking.languages`: the languages of the texts, as ISO 639-1 has them, without it German and English. The analyzer has to know each of them; without that, calls that need a mask are refused.
- `masking.patterns`: what says only in this installation who somebody is, as regular expressions for one area or for all, e.g. `{"name": "customer number", "area": "sales", "pattern": "\\bC-[0-9]{6}\\b"}`. The unit does not start with an expression that it cannot read.

Providers, models and rules are not settings. A person with the right `model.manage` enters them through K01, right after a sign-in at the IDM (LLD 5.1).

## Operations

Health as in every unit. One log line per request, without content. The notice `events of the catalogue` in the health report says since when events wait because the event transport does not take them; the change itself is in effect.

Each instance has a circuit breaker of its own for every provider. The operation `health` shows them to K15 (`degraded` if one is not closed), and the event `k10.provider.state` tells every change; if the event transport is away, only the last state is told later.

Every call to a provider has two entries `f.model`: one with the result `sent` before the provider gets anything, and one with its end. Without K13 nothing is sent. The error `k10.halted.call_unproven` means that a provider may have the data, but the caller has no answer, because K13 did not confirm the end with the token of the person or agent. Its origin says why: a refusal of K02 or `k13.forbidden.identity` when the access of the person ended during the call; otherwise K02 or K13 did not answer. The log line of the call says whether K10 has written the end on its own account. The entry that the error names says which model and provider it was (LLD 3.6).

The counter `mycelvion.k10.calls.lost` and the log line `a call to a model had no end in the evidence chain` stand for a call that the unit has closed with the reason `k10.internal.lost`: an instance has died during the call, or K13 did not answer at its end. The provider may have the data, and nobody got a complete answer. K16 has the cost if the answer had come; if the instance died before, only the bill of the provider shows it. See why the instance has ended, or what K13 had. Some such calls after a failure of K13 are normal. Two instances can report the same call; the chain has one end. The line `a call that seemed to have no end has one` means that an instance was very slow, or that the clock of K13 was set back.

The notice `lost calls` in the health report says why such calls stay without their end for now: K13 or the database does not answer, and the unit tries again every few minutes. `the clock of the database has gone back` means that this clock was ahead before, or is behind now: the unit reads the calls of the last day again at its next look, and the notice ends with that, within about four minutes. If it comes again, look at the clock. If it says `this unit may not write the type`, the chain has an entry that another unit has written. That is a security incident and does not end by itself: [what to do](../k13-acceptor/README.md#operations).

The counter `mycelvion.k10.costs.uncommitted` counts calls whose cost K16 did not take. The caller has got its answer; the amount is in the entry `f.model` of the run that the log line names, and is missing in the budgets and reports of K16.

The notice `masking` in the health report says why personal data cannot be masked: the analyzer does not answer, or it does not find everything in every language. Until that is repaired, only models work that may have personal data as it is; a call without such a model is refused with `k10.unavailable.masking`. The timer `mycelvion.k10.masking.duration` shows how long the search takes.

## Security notes

- A change of the catalogue takes effect only with its entry in the evidence chain. If the transaction fails after the entry was written, the entry stands for a change without effect, and its revision comes a second time.
- An entry in the catalogue lets nothing through by itself: K04 has to admit the model, and K03 decides about each call.
- A provider gets a text only after K03 and K04 have allowed its model for the data class of the call (I-19), and the caller an answer only after K13 has the entry about it (I-03).
- Personal data leaves the installation only to models that may have it (LLD 4). Placeholders and their values are only in the memory of a call. A search like this one finds most names, never all: what must not leave at all belongs into a data class that no model outside is allowed for.
- The token for the step of an agent counts once for all instances together; the database decides which of several uses is the first. A call that is not what the step names is refused, and the token is used all the same.
- Without an answer of K02, K03 or K04 there is no model for a call. An answer of K04 is used for at most 60 seconds, one of K02 for as long as K02 allows.
- Nothing is ever deleted, because evidence refers to it.
- The database holds no personal data except the pseudonyms in rules for one person, and no credential.
