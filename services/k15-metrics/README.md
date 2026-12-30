# k15-metrics

## Purpose

Keeps the measurements of all units for 13 months and answers questions about them ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 1 and 2). The collector ([k15-collector](../k15-collector/README.md)) brings every sample, as OTLP over HTTP; the program fetches nothing by itself.

This is a program that is not ours: [Prometheus](https://github.com/prometheus/prometheus), licence Apache-2.0. Version 3.13 is its long-term line, with fixes until 31 July 2027. `unit.json` says how it runs, `files/prometheus.yml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-metrics`.

## How a measurement is called here

| In the contract [`k15.telemetry.v1`](../../contracts/k15-telemetry.yaml) | In the store |
|---|---|
| Duration `mycelvion.k05.requests.duration`, in s | `mycelvion_k05_requests_duration_seconds_bucket`, `_sum` and `_count` |
| Counter `mycelvion.k05.events.published`, in {event} | `mycelvion_k05_events_published_total` |
| Level `mycelvion.k05.ready`, in {unit} | `mycelvion_k05_ready` |
| Attribute, e.g. `operation` | Label with the same name |
| Sender | Label `service_name`, e.g. `k05` or `k09-search` |
| This start of the sender | Label `instance`. The series `target_info` says for each of them which version runs in which installation |

## Operations

- **Space.** A series that a unit reports every 10 seconds takes about 5 MB in 13 months; Prometheus needs 1 to 2 bytes for a sample. A longer pause between two reports (`MYCELVION_<KNN>_TELEMETRY_INTERVAL`) takes less. Prometheus cannot thin out old measurements.
- **Full disk.** Nothing is deleted before its time. When there is no space, the store takes nothing more, and every unit says in its health report that nobody observes it.
- **Memory.** 512 MB are enough for some 100,000 series. Prometheus keeps its use below the limit of its container by itself.
- **Backup.** None. Measurements are not evidence, and a new installation starts without them.

## Before a new version

1. Stay on a long-term line. Read the release notes for changes to the OTLP receiver, to the names it makes, and to the data directory.
2. Set version and digest in `unit.json`.
3. The platform run in CI asks the store for all series. It fails when a unit is missing, or when something has arrived that the contract does not allow.

## Security notes

- Prometheus knows no users. Whom the companion lets in may ask everything and could also write. These are units and programs of K15 only.
- The interfaces that delete data or change the configuration stay switched off.
- The store holds no content and no person: the units and the collector leave both out (K15 LLD 2).
