# k15-collector

## Purpose

Takes the telemetry of all units: measurements, steps of runs, and log lines, as OTLP over HTTP. It keeps only what the contract [`k15.telemetry.v1`](../../contracts/k15-telemetry.yaml) allows and passes it on ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 2).

This is a program that is not ours: the [OpenTelemetry Collector](https://github.com/open-telemetry/opentelemetry-collector-releases), core distribution, licence Apache-2.0. `unit.json` says how it runs, `files/collector.yaml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-collector`; every unit may use it.

## What it does with a report

| Part of a report | Rule |
|---|---|
| Sender | The name comes from the certificate of the sender, which the companion passes on in the header `Mycelvion-Caller`. What the report says about itself is replaced |
| Names of attributes | Only those of the contract; the rest is dropped. The measurement, the step or the line then says in `dropped` how many were taken away |
| Values | Pseudonyms of people and e-mail addresses become `[person]`. In measurements and steps a value with a space becomes `[text]` |
| A report that cannot be filtered | Refused as a whole; the sender says so in its health report |

The units apply the same rules before anything leaves them. This filter is for the unit that does not.

Measurements go to the store [k15-metrics](../k15-metrics/README.md), log lines to [k15-logs](../k15-logs/README.md), steps to [k15-traces](../k15-traces/README.md). The collector keeps nothing and tries nothing twice: the sender gets the answer of the store. When the store is away, the unit says in its health report that nobody observes it, and sends again.

The alert `TelemetryDropped` names every sender from which something was dropped here. For measurements the store [k15-metrics](../k15-metrics/README.md) counts the marks itself, for lines and steps [k15-anomaly](../k15-anomaly/README.md) asks their stores. What the sender and the scope of a report have lost counts for the first record that comes with them. A unit cannot write the mark itself: the name is not on its list.

## Before a new version

1. Read the release notes of the core and the contrib repository for changes to the `transform` processor, its language (OTTL), and the path `otelcol.client.metadata`.
2. Set version and digest in `unit.json`, and in the test of [go-service](../../libs/go-service/README.md) that sends to the real program.
3. The platform run in CI sends reports of a broken unit and fails when one of their forbidden parts arrives in a store, or when a unit is missing there.

## Security notes

- Nothing but the companion reaches the program, and the program reaches nothing but the stores, through its companion.
- The language of the filter has no way to look into links between steps. No unit of ours sends links; those of a broken unit would pass.
- Names of measurements and steps, and the fixed part of a log line, come from the code of the sender and are not checked against a list.
