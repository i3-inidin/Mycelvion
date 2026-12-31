# go-features

## Purpose

Tells a component which of the operator's switchable features are on ([ADR-0028](../../docs/decisions/ADR-0028.md), [K18 LLD part 2](../../docs/components/K18-keys-package-operations/lld-features.md), 4.4 and 5). Consumers: the Go units of the components that the catalogue names under `enforced_by`: K01, K03, K04, K06, K09 and K11, first `k06-controller`.

| Package | What it does |
|---|---|
| `features` | Follows the state and answers from memory |
| `featurestest` | Plays K18 for the tests of a component: switches features on and off, tells changes over a real event transport, or gives no answer |

A component connects once, when it starts, and makes its questions then:

```go
switches, err := features.Connect(base, bus) // bus comes from events.Connect
...
front, err := switches.Guard("front.agents") // an error ends the start
...
if err := front.Check(area); err != nil { // k06.forbidden.feature_off
	return nil, err
}
```

| Who asks | How |
|---|---|
| A component that refuses the whole call (K04, K06, K09, K11) | `Guard.Check(area)` returns the error `forbidden.feature_off`, which must be in the error catalogue of the component |
| A component with another answer, or that leaves something out (K01) | `Switch.On(area)` |
| A component that prepares something for all areas (rules with `@feature` in K03) | `State()` returns what is on, and a channel that closes when it is no longer so |

`Guard` and `Switch` take several features when one of them is enough, e.g. the lookup of a contact in K09.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.features.v1` | 0.5 | called: `getFeatureState` with the purpose `system.feature-state` |
| `k18.events.v1` | 0.6 | watched: `k18.feature` on `mycelvion.k18.operations` |
| `k18.feature-catalogue.v1` | 0.4 | shipped with the library: the features and who enforces them |

A unit that connects has `k18.features.v1` under `calls` and the subject under `watches` in its `unit.json`.

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-features`. The tests of the connection start NATS with Docker; those of the follower run in an artificial time.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_K18_FEATURES_ADDRESS` | – | Address of the unit `k18-features` |

How often it asks and how long an answer counts is no setting; both belong to the design.

## Operations

- A unit starts and works without the state: every feature is off then. The notice `features` in its health report says why the state is unknown. The unit stays ready.
- The log says once that questions fail, once that the state has become unknown, and with every change how many features are on.
- K18 never goes back to a lower state version, unless the evidence chain itself was restored to an older state. Units that have run since before that refuse the lower version, so every feature is off there until they are started again.

## Security notes

- Unknown means off. Without an answer of K18 to a question of the last 60 seconds nothing is on.
- An event can only switch off. Whoever could forge one could not open anything with it.
- K18 tells a component only the features that it enforces, by its certificate.
- The caller of a unit learns only that something is not offered. Which feature is off, and whether its state is unknown, is in the log.
