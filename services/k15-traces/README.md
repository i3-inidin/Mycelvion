# k15-traces

## Purpose

Keeps the steps of all runs for 7 days and answers questions about them ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 1 and 2). A step is a request that a unit has answered or sent. Together they show the way of a run through the components, and where the first cause of an error lies. The collector ([k15-collector](../k15-collector/README.md)) brings the steps, as OTLP over HTTP.

This is a program that is not ours: [Tempo](https://github.com/grafana/tempo), licence AGPL-3.0, unchanged. `unit.json` says how it runs, `files/tempo.yaml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-traces`. The program takes steps at one port and answers questions at another; the companion leads `/v1/traces` to the first.

## Questions

| Question | Way |
|---|---|
| All steps of a trace | `GET /api/v2/traces/<trace>`; the identifier is in the field `trace` of log lines |
| Steps that failed | `GET /api/search?q={ status = error && resource.service.name = "k05" }` |
| Steps of a run | `GET /api/search?q={ span.run = "<run>" }` |

## Operations

- **Retention.** Tempo deletes what is older than 7 days by itself, within some hours.
- **Full disk.** The store takes nothing more, and every unit says in its health report that nobody observes it.
- **Backup.** None. Steps are not evidence.

## Before a new version

1. Read the release notes and the upgrade guide for changes to the storage format, to the names of the settings, and to the way one process works alone.
2. Set version and digest in `unit.json`.
3. The platform run in CI sends a step of a broken unit and asks the store for it.

## Security notes

- Tempo knows no users here. Whom the companion lets in may ask everything and could also write. These are units and programs of K15 only.
- The report about its use that Tempo sends to its makers is switched off, and the program has no way outside.
- The store holds no content and no person: the units and the collector leave both out (K15 LLD 2). Links between steps are the one part the collector cannot check; no unit of ours sends any.
