# k03-decision

## Purpose

Decides who may do what to which resource, and records every decision before it leaves. Design: [HLD](../../docs/components/K03-access-decision/hld.md), [LLD](../../docs/components/K03-access-decision/lld.md).

It answers questions about one or many resources for people, and hands out the catalogues. What it cannot do yet answers `k03.unavailable.not_built`: explanations and policy sets of areas. The shipped policy sets apply in every area.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k03.decision.v1` | 0.4 | provided |
| `k03.events.v1` | 0.2 | published |
| `k03.policy-schema.v1` | 0.12 | built in, with the policy sets of `contracts/k03-policies/` |
| `k03.catalogues.v1` | 0.8 | built in |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called; the facts of K02 directly, the rest through [go-trust](../../libs/go-trust/README.md) |
| `k02.events.v1` | 0.2 | watched: people and revocations |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13 and K14.

## Test

`go test ./...` in this directory. One test starts the event transport in a container; the others run the unit with the stand-ins of go-trust. On linux/amd64 one test downloads the pinned release of the Cedar CLI and compares it with cedar-go: every case of the contract, what fits the entity model, and 2,000 made-up questions.

The directory `src/domain/policy/generated/` holds copies of the policy sets and the entity model in `contracts/`. A test names the file to copy when one has changed.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K03_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K03_FACTS_ADDRESS` | `MYCELVION_K03_K02_ADDRESS` | Where K02 answers questions about people, if not where it issues tokens |

## Operations

- Health as in every unit. The contract's own `health` says `halted` when every question ends in a halt, and `degraded` when the unit decides but needs somebody, e.g. because the event transport is missing.
- Without the event transport a change of a person takes effect after ten seconds instead of at once.
- `a rule cannot be evaluated and denies` in the log is a defect of the named rule. It denies until the rule is changed.
- One log line per request, without content. `go test -bench . ./src/domain/decision` measures a decision without the network.

## Security notes

- The baseline and the default set are part of the program, so the signature of the release covers them. The baseline only forbids; the unit does not start with one that does not.
- A rule that cannot be evaluated denies. Cedar itself skips it, which could turn a denial into an allow.
- What a caller says about a resource either fits the entity model completely, or K03 refuses the question. It never overlooks an attribute.
- Facts of K02 are used for ten seconds, counted from the question. Without current facts there is no decision.
- A rule with an annotation K03 does not know is refused, so a misspelt `@feature` cannot switch a rule on for good.
- The unit keeps no data. Facts about people stay in memory for some seconds.
