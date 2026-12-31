# k15-metrics

## Purpose

Keeps the measurements of all units for 13 months, answers questions about them, and works out the alerts ([K15 LLD](../../docs/components/K15-observability-quality/lld.md) 1 to 3). The collector ([k15-collector](../k15-collector/README.md)) brings every sample, as OTLP over HTTP; the program fetches nothing by itself. [k15-dashboards](../k15-dashboards/README.md) shows the measurements, and [k15-anomaly](../k15-anomaly/README.md) compares them with the days before.

This is a program that is not ours: [Prometheus](https://github.com/prometheus/prometheus), licence Apache-2.0. Version 3.13 is its long-term line, with fixes until 31 July 2027. `unit.json` says how it runs, `files/prometheus.yml` what it does, `files/alerts/` when it raises an alert. The image without a shell (`distroless`) is used: in it is the program and nothing that could start another. The companion ([k18-companion](../k18-companion/README.md)) stands before it with the certificate `k15-metrics`.

## How a measurement is called here

| In the contract [`k15.telemetry.v1`](../../contracts/k15-telemetry.yaml) | In the store |
|---|---|
| Duration `mycelvion.k05.requests.duration`, in s | `mycelvion_k05_requests_duration_seconds_bucket`, `_sum` and `_count` |
| Counter `mycelvion.k05.events.published`, in {event} | `mycelvion_k05_events_published_total` |
| Level `mycelvion.k05.ready`, in {unit} | `mycelvion_k05_ready` |
| Attribute, e.g. `operation` | Label with the same name |
| Sender | Label `service_name`, e.g. `k05` or `k09-search` |
| This start of the sender | Label `instance`. The series `target_info` says for each of them which version runs in which installation |

## Alerts

The store raises the alerts and sends them to [k15-alerts](../k15-alerts/README.md), which passes them on. The level `page` calls the person on duty at once, `warning` waits until somebody looks. The text of an alert says where something is wrong, this table what to look at first. The health report of a unit is at `/readyz` on its health listener.

| Alert | Level | What to look at first |
|---|---|---|
| `UnitSilent` | page | The container of the unit, then its way to the collector. A unit that was taken out on purpose stays known for seven days |
| `UnitNotReady` | page | The health report of the unit: it names what is missing |
| `InstanceNotReady` | warning | The health report of this instance; the others do its work |
| `UnitNeedsAdministrator` | warning | The notices in the health report |
| `CertificateNotRenewed` | warning | K22, then the log of the unit. It has asked for a new certificate every minute for half an hour |
| `CertificateEnds` | page | The same. When the certificate has ended, nobody talks to the unit |
| `ClockUncertain` | warning | The time server of the machine. Certificates, step tokens and evidence need the right time |
| `DatabaseConnectionsShort` | warning | Requests will wait for the database: a slow query, or `MYCELVION_<KNN>_DATABASE_CONNECTIONS` |
| `MessagesWait` | warning | Whoever has to take the messages: the event transport, or K13 for evidence |
| `EventsNotHandled` | warning | The log of the unit named first: an event that does not fit its contract, or the cause of the failure |
| `TelemetryLost` | warning | The health report of the unit for the collector and its stores. The kind `measurement` can also be a mistake in the code of the unit |
| `TelemetryDropped` | warning | The code of the unit: it sends a name or a text for which [`k15.telemetry.v1`](../../contracts/k15-telemetry.yaml) has no place. After an update also the collector, which may still have the list of the version before. For lines and steps the alert lasts ten minutes; the stores show them with `{service_name="<unit>"} \| dropped!=""` and `{ span.dropped > 0 }`. A line keeps the names that the unit itself has left out in `left_out` |
| `SeriousError` | page | The code in the [error catalogue](../../contracts/) of the component: it says what the administrator does. The steps of the run show the first cause |
| `RepeatedError` | warning | The same for codes that can wait, from five times in 15 minutes. Often the caller is at fault |
| `ErrorBudgetUsedUp` | page | The codes that the unit answers with. Halts, full queues and what is not built yet do not count |
| `StepTokensRefused` | warning | Who shows these tokens: a clock that is wrong, a call that is repeated, or somebody who tries |
| `EvidenceHeartbeatMissing` | page | K13, then the event transport. K14 halts the platform without the heartbeat |
| `HaltActive` | page | K14: it says who has ordered the halt, and why |
| `SecondPersonNeeded` | page | The list of halts at K14: it says who wants to halt the installation or to go on, and why. Somebody else who may halt the installation confirms it within ten minutes; otherwise it lapses |
| `AreaBudgetNearlyUsed` | warning | K16. The owner of the area decides what happens at 100 % |
| `SearchSlow` | warning | The steps of `retrieve`: the index, or a connected system that answers slowly |
| `AnswersLate` | warning | The time of each step of an answer, `mycelvion.k05.answers.steps`: the search is K09, planning, writing and checking are models behind K10. Questions that wait in line begin their time only afterwards |
| `QualityTargetMissed` | warning | The dashboard `quality`, then the run at `k15-quality-runner`: it names the cases that went wrong, and why. For times also what else the platform did during the run |
| `RightsViolation` | page | The run at `k15-quality-runner`: it names the test person and the case. K21 has an incident about it. Halt the area at K14 if people work with the same documents, then look at the rules of K03 and at the rights that K09 has read from the source |
| `QualityRunMissing` | warning | The log of `k15-quality-runner`: it says why its runs fail |
| `DataRequestDelayed` | warning | The health report of the component that is named: it says why it does not confirm. With `k18` the keys of the person are not destroyed yet. K17 shows the request with its due day to the data protection officer of the area (`listRequests`). The legal month still has two weeks then |
| `DataRequestNearlyDue` | page | Call the data protection officers. K17 has the requests of that kind for them (`listRequests`), and its health report names the components that keep people waiting. If it names none, a decision of the officer is missing (K17 LLD 3.3), and nothing else tells them so. The law allows more time only if the person is told before the day (GDPR Art. 12(3)) |
| `AlertsWork` | none | Nothing: it is always there and shows that alerts arrive |

A new alert is a rule in `files/alerts/` with a level and a summary, a test in `files/alerts/tests/` in which it fires and one in which it stays quiet, and a row in this table. `tools/check_contracts.py` asks for all of it, and lets a rule use only what the contract says is measured. The tests run in the platform job before the store starts, and they alone need the directory `/tmp`.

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
