# k15-alerts

## Purpose

Collects the alerts of the metrics store ([k15-metrics](../k15-metrics/README.md)), makes one message of those that belong together, and passes it on to whoever has to know ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 1 and 3). The store decides what an alert is, this unit who hears of it, how soon and how often.

This is a program that is not ours: [Alertmanager](https://github.com/prometheus/alertmanager), licence Apache-2.0. `unit.json` says how it runs, `files/alertmanager.yaml` what it does. The image without a shell (`distroless`) is used: in it is the program and nothing that could start another. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-alerts`.

**Nobody gets a message yet.** K15 has no way outside, and how an alert reaches a person is open (K15 LLD 7, L15-3). Until then the unit only holds the alerts.

## What becomes of an alert

| Level | First message | Again, while the alert lasts |
|---|---|---|
| `page` | After 10 seconds | Every hour |
| `warning` | After a minute | Every 12 hours |
| `none` | At once | Every five minutes |

- All alerts with the same name are one message, however many units they name.
- An alert that follows from another gets no message: the errors of a unit that is not ready, and the refusals of all units while the evidence chain is missing. It can still be seen here.
- `AlertsWork` is always there. A receiver outside that misses it for some minutes knows that no alert can arrive, and has to say so itself.

## Operations

- **Restart.** The metrics store sends every alert that lasts again within a minute. The volume holds silences and what has been sent; without it, messages can come twice.
- **Failure.** There is one instance. While it is away, no alert is passed on.
- **Backup.** None.

## Before a new version

1. Read the release notes for changes to the configuration and to the interface `/api/v2`.
2. Set version and digest in `unit.json`.
3. The platform run in CI lets `amtool` check the file, and asks whether the alerts of the metrics store arrive.

## Security notes

- Alertmanager knows no users. Whom the companion lets in could also silence an alert: this is only the metrics store.
- The program has no way outside and holds no person. What an alert says are names of units, codes and numbers.
