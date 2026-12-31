# K15 Observability and quality: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.14 (an alert for late answers, 3; what an anomaly is, what does not count, and what happens after a finding, 5; what agents wanted and did not get, 2.1; the dashboards of `k15-dashboards`, 1.2, and how people reach them, L15-4; `k15-alerts` holds the alerts, 1.1 and 3; how an alert leaves the platform is open, L15-3; halts and the budgets of areas as measurements; rules of the alerts, 3; level of an error and error of the clock, 2.1; the collector marks what it takes away, 2; the programs of K15 and their ways, 1.1; runs are no dimension of measurements; deviations, 8; names in telemetry as a contract, sender from its certificate; how a unit reports, names for log lines) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k15-telemetry.yaml`](../../../contracts/k15-telemetry.yaml), [`k15-quality.openapi.yaml`](../../../contracts/k15-quality.openapi.yaml), [`k15-events.asyncapi.yaml`](../../../contracts/k15-events.asyncapi.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| OTel collector | Receives OTLP, filters attributes, routes to stores | OpenTelemetry Collector (Apache-2.0), gateway deployment |
| Metrics | Time series, alert rules | Prometheus (small profile) or Grafana Mimir (standard) |
| Logs | Structured logs without content | Grafana Loki |
| Traces | Request traces | Grafana Tempo |
| Dashboards | Operations, pilot targets, costs (from K16 reports) | Grafana |
| Alerting | Rules and routing to on-call (customer or INIDIN, per site) | Alertmanager |
| Quality runner | Runs test sets, computes pilot metrics | Go |
| Anomaly detector | Refusals and failures per agent, tool, action type and component; deviations | Go, reads Prometheus |

### 1.1 The programs and their ways

Two units are our own: [`k15-quality-runner`](../../../services/k15-quality-runner/README.md), which answers the contract `k15.quality.v1` and has the name `k15` in its certificate, and [`k15-anomaly`](../../../services/k15-anomaly/README.md).

The programs that are not ours run as units behind companions ([K18 LLD](../K18-keys-package-operations/lld.md) 5.1). Their configuration is in the directory `files/` of their service.

| Unit | Program in the smallest profile | Asked by |
|---|---|---|
| [`k15-collector`](../../../services/k15-collector/README.md) | OpenTelemetry Collector | every unit |
| [`k15-metrics`](../../../services/k15-metrics/README.md) | Prometheus | `k15-collector`, `k15-dashboards`, `k15-anomaly` |
| [`k15-alerts`](../../../services/k15-alerts/README.md) | Alertmanager | `k15-metrics` |
| [`k15-logs`](../../../services/k15-logs/README.md) | Grafana Loki, one process | `k15-collector`, `k15-dashboards` |
| [`k15-traces`](../../../services/k15-traces/README.md) | Grafana Tempo, one process | `k15-collector`, `k15-dashboards` |
| [`k15-dashboards`](../../../services/k15-dashboards/README.md) | Grafana | K01 (L15-4) |

The collector brings every report to its store and keeps nothing itself. It has no queue and tries nothing twice: the unit gets the answer of the store. When the store is away or busy, the unit keeps its report and sends it again (2.1); what a store refuses is lost, and the unit counts it. So there is one place where telemetry waits, and one that counts what is lost.

### 1.2 Dashboards

A dashboard is a file of `k15-dashboards`, and the program changes and keeps nothing. Each answers one question: does the platform work (`overview`), how is one unit (`unit`), what has a run caused in all components (`run`), and how long does the platform take compared with the targets of the designs (`times`).

- **People.** A panel can use only what the contract `k15.telemetry.v1` says is measured, and there is no person in it; CI checks it. A count of people comes from its component, for at least five of them (K15-D4), and gets its dashboard with the measurement.
- **Access.** Whoever gets to the program is a viewer without a name and sees all of it. K01 decides who gets there. The review role of K17 sees only counts of at least five people, and a run is the doing of one, so this role must not get to `run` and to questions of its own.

---

## 2. Telemetry rules

- **Allowed attributes:** component, operation, result class, error code, latency, sizes, model id, provider, task type, data class, area, agent pseudonym, run id, trace id.
- **Names for log lines only:** what helps an administrator to find a fault, e.g. the cause of an error, an address of the platform, or the version of a policy.
- **Never:** question or answer text, passages, document titles, person pseudonyms, e-mail addresses, tokens, IP addresses of end users.
- A run or trace id stands in steps and log lines, never in a measurement: the store keeps a series for every value.
- The contract [`k15.telemetry.v1`](../../../contracts/k15-telemetry.yaml) is the allow-list: every name, where it may be used, and what it holds. A new name is added there first, with the question whether it can ever hold content or a person.
- The collector drops any attribute not on the allow-list and writes into the measurement, the step or the line how many it has taken away (`dropped`). So the stores count drops per source (a rising count is an alert to the component owner).
- The collector takes the name of a sender from its certificate. No unit can report under the name of another.
- Logs are JSON with the same allow-list; free-text messages are fixed strings from the code. The one text that is not fixed is the cause of an error. Our code makes it, and it names a field that does not fit, never the value.
- Retention: metrics 13 months (downsampled), logs 30 days, traces 7 days.

### 2.1 How a unit reports

Every unit reports by itself, from its first start; a Go unit does it with [`libs/go-service/telemetry`](../../../libs/go-service/README.md), a Rust unit with [`libs/rust-service`](../../../libs/rust-service/README.md). Both read the names from the contract.

- **Two filters.** The unit applies the list before anything leaves it, also to the log of its container, which the collector never sees. The collector applies the list again. A log line names the attributes that were left out; measurements and steps take values only in the form of a name or reference, at most 128 characters without spaces.
- **People.** Pseudonyms of people and e-mail addresses in a text become `[person]`.
- **Way.** OTLP over HTTP in its JSON form, to the certificate name `k15-collector`, with the mutual TLS of the platform.
- **Not evidence.** No unit stops because the collector is away. It keeps at most 5,000 steps and 5,000 log lines, loses what comes after them, counts the loss, and says in its health report that nobody observes it.
- **Trace.** Every request and every call is a step of its own below the one that led to it, so a run can be followed through all components, and the first cause of an error is visible in each of them.

The contract also lists the measurements that all units have, and those of single components that alerts and dashboards use, each with its form, unit and attributes. A unit does not report a measurement that differs from what the contract says about its name, and counts it as lost. Other measurements are the unit's own affair.

| Measurement, after `mycelvion.<kNN>.` | Attributes | Meaning |
|---|---|---|
| `requests.duration` | operation, caller, code, alert | Requests the unit answered, by duration. `alert` is what the error catalogue wants K15 to do with the code (ADR-0042): `none`, `warning` or `page` |
| `calls.duration` | provider, operation, code | Requests the unit sent, by duration |
| `refusals` | agent, tool, action_type, code | What agents wanted and did not get, because it was refused, halted or failed. Every request of an agent that ends with an error counts by itself, without tool and type of the action. A crossing that refuses inside an answer, such as K11 with a declared action, counts it and names both |
| `ready`, `notices` | – | 1 if the unit is ready; number of faults that need an administrator |
| `certificate.remaining` | – | Seconds until the certificate of the unit ends |
| `clock.error` | – | Largest error in seconds that the clock of the machine can have, as its kernel says; it grows while no time server is heard |
| `process.memory`, `process.tasks` | – | Memory and tasks of the process |
| `telemetry.lost` | kind | Measurements, steps and lines the collector never got |
| `database.connections` | kind | Units with a database: connections in use, and how many there can be |
| `outbox.age` | kind | Units that keep messages until somebody takes them: seconds for which the oldest one waits that could not be sent |
| `events.published`, `events.handled` | subject, outcome | Events given to the transport; events of other units, by what became of them |
| `events.delay` | subject | Time from an event until the unit has handled it |
| `halts.in-force`, `halts.age` | kind | Only K14: halts in force by their scope, and seconds since the oldest of them was ordered |
| `confirmations.waiting` | kind | Only K14: halts and releases of the installation that wait for a second person |
| `budgets.used` | area, kind | Only K16: share of a budget of an area that is used in the running period; kind is e.g. `hard-month` |

---

## 3. Alerts

The rules are files of the [metrics store](../../../services/k15-metrics/README.md), each with a test in which it fires and one in which it stays quiet. An alert has a level, with the words of the error catalogues (ADR-0042): `page` calls the person on duty at once, `warning` waits until somebody looks. Its text says where something is wrong; the README of the store says what to look at first.

An alert on a name that nobody measures never fires, and nobody notices. So CI checks that the rules use only the measurements of the contract `k15.telemetry.v1`. One alert, `AlertsWork`, is always there: whoever misses it knows that no alert can arrive.

The unit `k15-alerts` makes one message of all alerts with the same name, repeats it while the fault lasts, and leaves out what follows from another alert, such as the refusals of all units while the evidence chain is missing.

| Alert | Condition | Rule |
|---|---|---|
| Evidence gap | K13 heartbeat missing, or no time stamps from outside (`system.timestamp.gap`), of which `k13-checkpoint` has a notice in its health report | `EvidenceHeartbeatMissing`, `UnitNeedsAdministrator` |
| Halt active | Any K14 halt, with scope: `mycelvion.k14.halts.in-force` > 0 in any instance; how long it lasts says `halts.age` | `HaltActive` |
| Second person | A halt of the installation, or its release, waits for a second person, who has ten minutes: `mycelvion.k14.confirmations.waiting` > 0 in any instance | `SecondPersonNeeded` |
| Crossing latency | K05 p95 above its target per question class (K05 LLD 6), for the first claim or for the whole answer; K09 p95 > 2.5 s. Both in 15 min with at least 20 questions | `AnswersLate`, `SearchSlow` |
| Error budget | 5xx rate > 1 % for 10 min per component. Halts and what is not built yet do not count | `ErrorBudgetUsedUp` |
| Single errors | An error code has the level `page`, or `warning` and comes five times in 15 min | `SeriousError`, `RepeatedError` |
| Clock skew | > 1 s against NTP on any node | `ClockUncertain` |
| Certificate and key expiry | < 7 days for keys and external certificates; for K22 component certificates (24 h): renewal missed or revocation list older than the K22 LLD allows | `CertificateNotRenewed`, `CertificateEnds`; with an old revocation list a unit is not ready |
| Step token refusals | Crossings refuse step tokens (`t.step` with `refused`) above the baseline: five in an hour and three times the usual | `StepTokensRefused` |
| Telemetry drops | Allow-list drops or `telemetry.lost` rising | `TelemetryDropped`, `TelemetryLost` |
| Budget | Area budget at 90 %: `mycelvion.k16.budgets.used` ≥ 0.9 | `AreaBudgetNearlyUsed` |
| State of a unit | It is silent or not ready, needs an administrator, runs out of database connections, or cannot get rid of messages or handle events | `UnitSilent`, `UnitNotReady`, `InstanceNotReady`, `UnitNeedsAdministrator`, `DatabaseConnectionsShort`, `MessagesWait`, `EventsNotHandled` |

---

## 4. Quality measurement (ADR-0009)

- **Test sets** per installation: questions with expected claims (and their sources), expected abstentions, and rights cases (users who must not see certain answers). Versioned in the installation's GitOps repository; the demo data set ships with the product.
- **Runs:** nightly and after every update; the runner uses dedicated test identities (service persons in a test group) so that rights cases are real.
- **Metrics:** share of answers with evidence and status (target 100 %), correct abstentions (≥ 90 %), correct evidenced answers (≥ 80 % → ≥ 90 %), rights violations (0), evidence gaps (0), p95 latency per question class (first verified claim and complete answer, ADR-0040).
- **Regression:** a drop of more than 3 points or any rights violation raises `k15.quality.regression`; a rights violation also raises an incident for K21 and can trigger a K14 halt by rule.

---

## 5. Anomaly detection

The unit [`k15-anomaly`](../../../services/k15-anomaly/README.md) compares, for every agent, tool, action type and component, what was refused and what has failed with a rolling baseline: the last hour with the same hour of the last 7 days. Deviations above a threshold (default z ≥ 4 and at least 20 events) produce `k15.anomaly`, consumed by K14 and K21 (stage 2) and shown in the dashboard `overview`. People are never a dimension.

- **What counts.** Refused is what ends with an error code of the class `forbidden`, whoever has refused it: K03, a crossing, K11 or K20. Failed is what ends with `internal` or `unavailable`, except a full queue and what is not built yet. Components are compared by the requests they answer (`requests.duration`), the others by what agents did not get (`refusals`, 2.1).
- **Halts do not count.** People have ordered them, or K14 knows the reason, and there is an alert (3). While a released halt is under observation, it still refuses all actions, and any finding brings it back (K14 LLD 3.4). If its own refusals were a finding, nobody could ever release a halt.
- **z** is the distance from the average of the days in standard deviations. Rare things vary by chance alone, so the standard deviation counts as at least the root of the average and as at least one event.
- **Days.** Only days on which units have reported in the same hour count. With fewer than three nothing is found, and the measurement `k15.baseline.days` says so.
- **After a finding** the count of the same subject begins anew, and it is compared again after five minutes. So K14 hears within its observation that something goes on, and never of what happened before the release.
- **No memory.** The unit keeps nothing. After a start it can tell once more what it had told in the last hour.

**Plan estimates (ADR-0020).** From `t.step` entries K15 compares each step's estimate with its actual duration per agent version, tool and crossing, and the rate of failed steps, retries and plans closed after a second failure. Systematic underestimation (steps that run into their cap) and rising retry rates produce `k15.anomaly` for K21; the caps themselves are never raised by K15.

---

## 6. Tests

Marker injection (content never reaches stores), alert rules with synthetic signals, quality runner reproducibility, aggregation minimum.

---

## 7. Open points

| No. | Point | Proposal |
|---|---|---|
| L15-1 | Who receives alerts at site A/B/C | Defined per operating model in the service agreement |
| L15-2 | Human rating of answer quality beyond test sets | Sampled review by owners in stage 2, aggregated only |
| L15-3 | How an alert leaves the platform. K15 has no way outside (K18 LLD 6.3), so the person on duty hears nothing | One address per level that the operator sets, a mail server or a web hook, as the only way out of `k15-alerts`. The message names units, codes and numbers, never a person or content |
| L15-4 | How people open the dashboards. K01 is a consumer of `k15-dashboards`, but its LLD has no way for a program that is not ours | A path of the web surface that K01 passes on to `k15-dashboards`, after its own check of the role and without its cookies and tokens; for the review role of K17 only the paths of dashboards without single runs |

---

## 8. Deviations

What the code does differently from the sections above, and what it does not do yet.

| Section | Deviation |
|---|---|
| 1 | No dashboard for the pilot targets and for the costs yet: nobody measures them. Nobody can open the dashboards, because K01 has no way to them (L15-4) |
| 2 | Prometheus cannot thin out old measurements. It keeps every sample for 13 months, about 5 MB for a series |
| 2, 3 | `TelemetryDropped` sees what the collector takes from measurements. Nothing asks the stores for lines and steps yet how much was dropped there |
| 3 | No rule for what nobody measures yet: keys and external certificates that end |
| 3 | Nobody is told: the alerts arrive at `k15-alerts`, which has no receiver (L15-3) |
| 5 | Tools and types of actions have no numbers yet: the crossings that know them (K11, K20) do not count their refusals (2.1) |
| 5 | Estimates are not compared with durations, and neither are retries. A component sees only its own entries in the evidence chain (K13 LLD 5.1), so K15 cannot read `t.step`. The crossing that takes a step knows both numbers and would have to measure them. Plans that failed: `k02.task-plan.closed` does not name the agent |
