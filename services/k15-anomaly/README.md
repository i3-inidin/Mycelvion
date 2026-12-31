# k15-anomaly

## Purpose

Finds out what is refused or fails far more often than usual, and tells others about it ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 5): K21 makes an incident of it, and K14 brings back a halt that was just released.

It also counts the lines and steps from which the collector had to take something away, for an alert of k15-metrics.

Once a minute the unit takes the errors of the last hour from [k15-metrics](../k15-metrics/README.md) and compares them with the same hour of the last seven days, for every agent, tool, type of actions and component.

| Metric | Error codes |
|---|---|
| `refused` | `forbidden.*` |
| `failed` | `internal.*` and `unavailable.*`, without `not_built` and `overloaded` |

It is a finding when there were at least 20 of them and they are at least 4 standard deviations above the average of the days. Rare things vary by chance alone, so the standard deviation counts as at least the root of the average and as at least one.

- **Halts do not count.** People have ordered them, or K14 knows the reason. If the refusals of a halt were a finding, K14 could never release it.
- **After a finding** the count of this subject begins anew, and the unit looks at it again after five minutes. So a finding never tells what an earlier one has told, and something that goes on is told again.
- **Too few days.** Only days on which units have reported count. With fewer than three the unit finds nothing, and the measurement `baseline.days` says so.

**Marks of the collector.** The collector ([k15-collector](../k15-collector/README.md)) writes into a record how much it had to take away, because [`k15.telemetry.v1`](../../contracts/k15-telemetry.yaml) does not allow it. k15-metrics sees this mark in measurements by itself. For the other records, the unit asks [k15-logs](../k15-logs/README.md) and [k15-traces](../k15-traces/README.md) every 30 seconds, how many of the last ten minutes have the mark, and reports the numbers as `telemetry.dropped`, by sender and kind. The alert is `TelemetryDropped`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k15.events.v1` | 0.3 | published: `k15.anomaly` |
| `k15.telemetry.v1` | 0.19 | the measurements `requests.duration`, `refusals` and `ready` of all units are read, `baseline.days`, `anomalies.found` and `telemetry.dropped` reported |

The unit provides no operations. Prometheus has an interface of its own, which is no contract of ours; the unit uses only the question about one moment (`/api/v1/query`), which Loki has too (`/loki/api/v1/query`), and of Tempo the question for one number (`/api/metrics/query`).

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, the event transport, `k15-metrics`, `k15-logs` and `k15-traces`.

## Test

`go test ./...` in this directory. The tests need Docker: they start the store with the image and the configuration of `k15-metrics`, fill it with several days, and start `k15-logs` in the same way, and the event transport. `k15-traces` is played; the platform run in CI asks the real one.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), and these:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K15_K15_METRICS_ADDRESS` | – | https address of `k15-metrics` |
| `MYCELVION_K15_K15_LOGS_ADDRESS` | – | https address of `k15-logs` |
| `MYCELVION_K15_K15_TRACES_ADDRESS` | – | https address of `k15-traces` |
| `MYCELVION_K15_ANOMALY_EVENTS` | `20` | Fewer errors than this are never a finding (5 to 1000) |
| `MYCELVION_K15_ANOMALY_DEVIATION` | `4` | Standard deviations above the average that make a finding (2 to 20) |
| `MYCELVION_K15_ANOMALY_PAUSE` | `1m` | Pause between two comparisons (1 s to 5 min) |

## Operations

- **A finding** is a line `anomaly found` in the log, with the subject, the number and the most frequent error code. The dashboard `overview` shows these lines. What to look at first: the dashboard `unit` of the component in the error code, then a run with this code.
- **The store is away.** The health report has the notice `comparison`, and the unit tries again after the pause. Meanwhile it finds nothing.
- **The store for lines or steps is away.** The health report has the notice `marks of the collector`. The unit reports what the other store says and nothing about this one, so an alert about its records ends.
- **The event transport is away.** The finding is told with one of the next comparisons, as long as the errors are not older than an hour. The health report has the notices `events` and `comparison`.
- **State.** The unit keeps nothing. After a start it can tell once more what it had told in the last hour.
- **During a halt** it goes on: it asks nothing of the trust kernel and gives nobody anything.

## Security notes

- The unit reads names of agents, tools, types of actions, components and error codes. There is no person among them, and no content.
- It could ask the stores for lines and steps everything, as every unit that may use them (K15 LLD 2). It asks only for numbers per sender, never for a line, a step or a run.
- A component is known by its certificate, which the collector of K15 checks, so no unit can cause a finding about another one. Which agent was refused, the refusing unit takes from the checked token.
- A finding is a reason to look, not a proof; the evidence chain has the proofs. It stops nothing by itself: K14 halts only by its own rules.
