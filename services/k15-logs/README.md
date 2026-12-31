# k15-logs

## Purpose

Keeps the log lines of all units for 30 days and answers questions about them ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 1 and 2). The collector ([k15-collector](../k15-collector/README.md)) brings them, as OTLP over HTTP.

This is a program that is not ours: [Loki](https://github.com/grafana/loki), licence AGPL-3.0, unchanged. `unit.json` says how it runs, `files/loki.yaml` what it does. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-logs`.

## How a line is kept here

| Part of a line | In the store |
|---|---|
| Sender | Label `service_name`, e.g. `k05` or `k09-search`. A question has to name it, at least as `{service_name=~".+"}` |
| This start of the sender | Label `service_instance_id` |
| Message, a fixed text of the code | The line |
| Attributes, e.g. `operation`, `code`, `run`, `trace`, and the level (`severity_text`) | Fields of the line, e.g. `{service_name="k05"} \| run="<run>"` |

## Operations

- **Retention.** Loki deletes what is older than 30 days by itself, within some hours.
- **Late lines.** A unit keeps up to 5,000 lines while the store is away and sends them afterwards. Loki takes them as long as they are newer than a week and follow each other. What it does not take, the unit counts as lost.
- **Full disk.** The store takes nothing more, and every unit says in its health report that nobody observes it. The logs of the containers still have all lines.
- **Backup.** None. Log lines are not evidence.

## Before a new version

1. Read the release notes and the upgrade guide for changes to the OTLP endpoint, to retention, and to the schema of the index.
2. A new schema gets an entry of its own in `schema_config` with a date in the future; the old one stays as long as there are lines from its time.
3. Set version and digest in `unit.json`.
4. The platform run in CI sends lines of a broken unit and asks the store for them.

## Security notes

- Loki knows no users here (`auth_enabled: false`). Whom the companion lets in may ask everything and could also write. These are units and programs of K15 only.
- The report about its use that Loki sends to its makers is switched off, and the program has no way outside.
- The store holds no content and no person: the units and the collector leave both out (K15 LLD 2).
