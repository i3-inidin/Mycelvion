# k18-features

## Purpose

Keeps the switches of the features whose use may be legally restricted, per area. The operator decides ([ADR-0028](../../docs/decisions/ADR-0028.md)); this unit judges nothing, proves every change and tells the components that enforce it. Design: [HLD](../../docs/components/K18-keys-package-operations/hld.md), [LLD part 2](../../docs/components/K18-keys-package-operations/lld-features.md).

Built so far: people see the features with their history and switch them off, and components read the state. Nobody can switch anything on yet, so every feature stays off.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.features.v1` | 0.2 | provided; the three operations of an activation answer `k18.unavailable.not_built` |
| `k18.feature-catalogue.v1` | 0.4 | shipped with the unit: the features and who enforces them |
| `k18.events.v1` | 0.5 | published: `k18.feature` |
| `k13.evidence.v1` | 0.4 | called: writes the entries `k18.feature` and finds them again |
| `k03.decision.v1` | 0.6 | called: `feature.manage` on `<feature>@<area>` for every area of a request |
| `k18.key-service.v1` | 0.6 | called: seals the reasons people write, with `k18.data` |
| `k02.identity.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, the key service of K18, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md). The tests of `src/domain` need no containers.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K18_`, and:

| Setting | Default | Meaning |
|---|---|---|
| `COMPARISON_INTERVAL` | `1m` | Time between two comparisons with the evidence chain, from `1s` to `1m` |

Which features exist is no setting: the catalogue belongs to the release.

## Operations

- The unit is ready when it has compared its state with the evidence chain once and has taken over the catalogue of the release. Until then components get `k18.halted.provider`, and to them every feature is off.
- Later comparisons that fail are the notice `comparison of the features` in the health report. The state stays readable, also during a halt; nobody can switch anything without the evidence chain.
- The notice `events of the switches` says since when events wait because the event transport does not take them. The change itself is in effect, and components learn it when they ask the next time.
- After a restore of the database nothing has to be done: the first comparison brings back what the chain has and the backup has not. These changes have no person and no reason here; both are at their entry in the evidence chain, the reason as its hash.
- Without the key service nobody can read the reasons or switch a feature off (`k18.halted.keys`). To stop something without it, use a halt of K14.
- Several instances can run. One of them changes something at a time.

## Security notes

- The evidence chain decides what the state is. An entry that nobody can match with a stored change takes effect; a change without an entry never does.
- A component gets only the features that it enforces, by its certificate.
- Only a person switches a feature, only K01 passes their request on, and K03 decides for every area. A token that names an agent is refused whatever K03 says.
- What people write is sealed before it reaches the database and is bound to its hash in the evidence chain. It never leaves the unit except to the administrators of the feature.
- A release that lacks a feature switches it off with evidence before it forgets it. A release with an older catalogue changes nothing.
- Nothing is ever deleted or altered, because evidence refers to it.
