# k10-quality-runner

## Purpose

Finds out how good each model is at each task type, so that the gateway can choose by measured quality (`best`, `cheapest`) and not by what vendors say. Design: [HLD](../../docs/components/K10-model-gateway/hld.md) K10-D5, [LLD](../../docs/components/K10-model-gateway/lld.md) 5.2.

The unit asks every model of the catalogue the questions of the test sets and hands in the share of right answers. Rules decide what is right, never another model.

| Test set | Questions | What it is about |
|---|---|---|
| `answer@1` | 10 | Answers from passages, also when they do not have the answer or try to give the model orders |
| `summarise@1` | 8 | Short summaries with the main facts |
| `extract@1` | 9 | One value out of a text, or that it is not there |
| `classify@1` | 10 | One class out of several |
| `code@1` | 9 | What short programs do |
| `reasoning@1` | 8 | Tasks that need several steps |
| `research@1` | 8 | Answers that only several passages together give |

The sets are in English and German, in [src/domain/measuring/sets](src/domain/measuring/sets). A set that changes gets the next version; every model then gets a new result.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k10.model.v1` | 0.7 | called: `listModels`, `generate`, `recordQuality` |
| `k02.identity.v1`, `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

It provides no contract.

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and the gateway.

## Test

`go test ./...` in this directory, in CI. A stand-in plays the gateway: one of its models knows all answers, one knows none, and one is refused. The schedule is tested with a clock of its own, so a week takes no time.

## Configuration

In addition to the settings of every unit ([go-service](../../libs/go-service/README.md)) and of the trust kernel ([go-trust](../../libs/go-trust/README.md)):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K10_K10_ADDRESS` | – | https address of the gateway |
| `MYCELVION_K10_QUALITY_PAUSE` | `5m` | Pause between two looks at the catalogue |

K02 gives the unit a token only if its configuration lists it among the services:

```json
{ "name": "k10-quality-runner", "scopes": ["read:model"], "areas": ["platform"] }
```

The questions count as calls of that area: its rules decide which models may be asked at all, K04 has to have admitted them there, and its budget pays. A result counts for the whole installation. Without areas in the list, K02 takes the first of the installation.

## Operations

Health as in every unit. A model is measured within minutes after it came into the catalogue or its version changed, and again after a week. That takes 62 calls per model.

The notice `measurements` in the health report names every model that could not be measured, with the test set and the error of the gateway, such as `k10.forbidden.no_model` for a model without admission or `k10.forbidden.budget`. The unit tries such a model again after an hour. Until then it keeps its last result, and a new one can only be used where a rule or a call names it (`fixed:`).

The log names every question that a model has answered wrong, by its name in the test set.

One instance is enough. Two would measure everything twice.

## Security notes

- The test sets are public and hold no data of the installation. The unit sees neither content nor people.
- The unit has no way around the gateway: admission, access decision, masking, budget and evidence are the same as for every other call. It holds no credential of a provider.
- All calls for a result and the result itself are entries of one run in the evidence chain.
- A result is never estimated. When one question of a set cannot be asked, there is no result.
