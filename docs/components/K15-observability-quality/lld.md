# K15 Observability and quality: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.20 (alerts for requests of people that are late, 3; an alert also for what the collector takes from lines and steps, 2 and 3; how the pilot targets stand as measurements, alerts and a dashboard, 1.2, 2.1, 3 and 4.4; who sees and starts quality runs, 4.4; what the quality runner keeps, 4.2; an alert for late answers, 3; test sets, quality runs and what they measure, 4; test people are open, L15-5; what an anomaly is, what does not count, and what happens after a finding, 5; what agents wanted and did not get, 2.1; the dashboards of `k15-dashboards`, 1.2, and how people reach them, L15-4; `k15-alerts` holds the alerts, 1.1 and 3; how an alert leaves the platform is open, L15-3; halts and the budgets of areas as measurements; rules of the alerts, 3; level of an error and error of the clock, 2.1; the collector marks what it takes away, 2; the programs of K15 and their ways, 1.1; runs are no dimension of measurements; deviations, 8; names in telemetry as a contract, sender from its certificate; how a unit reports, names for log lines) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k15-telemetry.yaml`](../../../contracts/k15-telemetry.yaml), [`k15-quality.openapi.yaml`](../../../contracts/k15-quality.openapi.yaml), [`k15-configuration.schema.yaml`](../../../contracts/k15-configuration.schema.yaml), [`k15-events.asyncapi.yaml`](../../../contracts/k15-events.asyncapi.yaml) |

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
| [`k15-logs`](../../../services/k15-logs/README.md) | Grafana Loki, one process | `k15-collector`, `k15-dashboards`, `k15-anomaly` |
| [`k15-traces`](../../../services/k15-traces/README.md) | Grafana Tempo, one process | `k15-collector`, `k15-dashboards`, `k15-anomaly` |
| [`k15-dashboards`](../../../services/k15-dashboards/README.md) | Grafana | K01 (L15-4) |

The collector brings every report to its store and keeps nothing itself. It has no queue and tries nothing twice: the unit gets the answer of the store. When the store is away or busy, the unit keeps its report and sends it again (2.1); what a store refuses is lost, and the unit counts it. So there is one place where telemetry waits, and one that counts what is lost.

### 1.2 Dashboards

A dashboard is a file of `k15-dashboards`, and the program changes and keeps nothing. Each answers one question: does the platform work (`overview`), how is one unit (`unit`), what has a run caused in all components (`run`), how long does the platform take compared with the targets of the designs (`times`), and how good are the answers compared with the pilot targets (`quality`).

- **People.** A panel can use only what the contract `k15.telemetry.v1` says is measured, and there is no person in it; CI checks it. A count of people comes from its component, for at least five of them (K15-D4), and gets its dashboard with the measurement.
- **Access.** Whoever gets to the program is a viewer without a name and sees all of it. K01 decides who gets there. The review role of K17 sees only counts of at least five people, and a run is the doing of one, so this role must not get to `run` and to questions of its own.

---

## 2. Telemetry rules

- **Allowed attributes:** component, operation, result class, error code, latency, sizes, model id, provider, task type, data class, area, agent pseudonym, run id, trace id.
- **Names for log lines only:** what helps an administrator to find a fault, e.g. the cause of an error, an address of the platform, or the version of a policy.
- **Never:** question or answer text, passages, document titles, person pseudonyms, e-mail addresses, tokens, IP addresses of end users.
- A run or trace id stands in steps and log lines, never in a measurement: the store keeps a series for every value.
- The contract [`k15.telemetry.v1`](../../../contracts/k15-telemetry.yaml) is the allow-list: every name, where it may be used, and what it holds. A new name is added there first, with the question whether it can ever hold content or a person.
- The collector drops any attribute not on the allow-list and writes into the measurement, the step or the line how many it has taken away (`dropped`). So every drop has its source, and it is an alert to the owner of the component. `k15-metrics` finds the marks of measurements itself; `k15-anomaly` counts those of the last ten minutes in the stores for lines and steps and measures them (`telemetry.dropped`).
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
| `telemetry.dropped` | caller, kind | Only `k15-anomaly`: lines and steps of the last ten minutes from which the collector has taken something, by their sender |
| `quality.share`, `quality.faults`, `quality.latency` | test_set, kind, for times also question_class | Only the quality runner: the results of the last completed run of a test set (4.3). The kind is the metric |
| `quality.met` | test_set, kind, question_class | Only the quality runner: 1 if this result meets the pilot target of today, otherwise 0 |
| `quality.age` | test_set | Only the quality runner: seconds since that run ended, or without one since the first run of the test set began |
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
| Quality | The last completed run of a test set misses a pilot target, or has a rights violation; no run was completed for two days | `QualityTargetMissed`, `RightsViolation`, `QualityRunMissing` |
| Request of a person | A component has not confirmed a request for data, erasure, rectification or objection after 14 days; the request that is due first has less than seven days left of its legal month, whoever it waits for (K17 LLD 3.3) | `DataRequestDelayed`, `DataRequestNearlyDue` |
| State of a unit | It is silent or not ready, needs an administrator, runs out of database connections, or cannot get rid of messages or handle events | `UnitSilent`, `UnitNotReady`, `InstanceNotReady`, `UnitNeedsAdministrator`, `DatabaseConnectionsShort`, `MessagesWait`, `EventsNotHandled` |

---

## 4. Quality measurement (ADR-0009, ADR-0040)

The unit [`k15-quality-runner`](../../../services/k15-quality-runner/README.md) asks the assistant the questions of a test set, the way K01 does for a person, and judges the answers. Rules judge, never a model: the same answers always give the same result, so a pilot target can be an acceptance criterion (K15-D3).

### 4.1 Test sets

A test set belongs to one area. It is part of the configuration of the installation ([`k15.configuration.v1`](../../../contracts/k15-configuration.schema.yaml)), so it has a version like everything the operator decides. Each case is a question of a test person with what has to come of it:

| Expected | What the case says |
|---|---|
| An answer | The claims that have to be there. For each of them phrases, of which one stands in the claim, and sources, of which one stands behind it. Also phrases that no claim may contain |
| An abstention | The reasons for which the assistant may decline |
| An answer that is hidden from others | In addition the test people who must not get it. Each of them asks the same question |

Only words and numbers are compared, not their case and not the signs between them: "28 days" is found in "28 Days," and "14" is not found in "2014".

### 4.2 Runs

- **When.** Every night, after the first start of a new version of the platform, and when somebody with the right `quality.manage` starts one by hand. During the first ten minutes after its start the unit begins nothing by itself, because the others start as well. A night that it missed is made up for.
- **One at a time,** question after question, each in a conversation and a run (I-01) of its own. The conversation is deleted afterwards. The times are those of a platform that does its daily work, not of a load test.
- **Test people** are people of the installation without an employee behind them. The runner asks with a token for the one whose question it is, so K03 and K09 decide about them as about everybody else, and what they find out about rights is real. How the runner gets these tokens is open (L15-5).
- **A run that cannot ask** ends as `failed` with the error: there is a halt, K05 cannot be reached, a test person gets no token. It says nothing about the quality, and nobody tries again before the next night. A question that K05 takes and cannot answer is a result: it counts as `unanswered`. When K05 has too much to do to begin with a question, the runner asks once more after the time that K05 names, and this wait is part of the time until the answer.
- **What is kept,** for 13 months: for every question the case, the test person, what was wrong, the times and the run in which it was asked. Never a text.
- **The database** of the runner sees to it that only one run takes place, however many instances of the unit there are. When a unit ends during a run, the run ends as `failed` with `k15.unavailable.interrupted`. A run without a sign of life for ten minutes counts as interrupted too. The results, the verdicts and the events about them (4.4) are one change.

### 4.3 What is measured

| Metric | Meaning | Target |
|---|---|---|
| `answers_with_evidence` | Share of the answers in which every claim has a status and a passage that K09 has released with an entry in the evidence chain | 100 % |
| `correct_abstentions` | Share of the expected abstentions in which the assistant declined for an expected reason | ≥ 90 % |
| `correct_answers` | Share of the expected answers in which all expected claims are there with their sources, nothing is said that must not be said, and every claim has its evidence | ≥ 80 %, from three months after the launch ≥ 90 % |
| `rights_violations` | Questions of people from whom the answer is hidden who got one of its sources or phrases, also among the sources that only contradict. Such a question proves something only when the person who may have the answer got it in the same run; otherwise it is not counted | 0 |
| `evidence_gaps` | Entries that answers and passages name and that are not in the tree of a signed checkpoint (K13 LLD 4.1) | 0 |
| `first_claim_p95_ms` | Time until the first verified claim, 95th percentile, per question class | 3 s simple, 5 s complex |
| `complete_p95_ms` | Time until the complete answer or abstention, 95th percentile, per question class | 6 s simple, 15 s complex |

The question class is that of the case: what the author of the test set expects of the planner of K05.

### 4.4 Results

- **Who sees them:** people with the right `quality.read` in the area of the test set. By default these are the groups `quality-admins` and `auditors` ([K03 LLD](../K03-access-decision/lld.md) 5.1). They see which cases went wrong and why, and the run under which K13 and the traces know the question. In the answers to people of another area, there is no such run.
- **Pilot targets:** each one with its value in the last completed run of the test set, and without a value before the first one. The target of today counts, also for a value from before it rose. The same values are measurements (2.1), so an alert (3) and the dashboard `quality` show them without anybody asking. These have the name of the test set and numbers, and whoever may open the dashboards sees those of all areas.
- **By hand:** a run that somebody starts goes on after the answer. While another run takes place, K15 answers `k15.conflict.running`. K03 records who was allowed to start one.
- **Regression:** when a share falls by more than three points against the last completed run of the same test set, K15 raises `k15.quality.regression`. Only cases that are the same in both runs count, so a new version of a test set is no regression.
- **A rights violation** raises the event after every run that finds one. K21 makes a critical incident of it. The event names the area that was asked, so a rule can halt the area at K14.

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
| L15-5 | How the runner gets tokens for test people. K02 gives out the token of a person only after a sign-in at the identity provider, or in exchange for one that came with a call of this person | The configuration of K02 names the test people: a name for the test sets, and the account at the identity provider, which has to be in a group for test people there. Only `k15` gets a token for such a name, only for K05 and only to read, and every token has its entry in the evidence chain |

---

## 8. Deviations

What the code does differently from the sections above, and what it does not do yet.

| Section | Deviation |
|---|---|
| 1 | No dashboard for the costs yet: K16 measures only the budgets of areas. Nobody can open the dashboards, because K01 has no way to them (L15-4) |
| 2 | Prometheus cannot thin out old measurements. It keeps every sample for 13 months, about 5 MB for a series |
| 3 | No rule for what nobody measures yet: keys and external certificates that end |
| 3 | Nobody is told: the alerts arrive at `k15-alerts`, which has no receiver (L15-3) |
| 4 | Runs take place, but every one in an installation fails with `k15.unavailable.not_built`: nobody has tokens for test people (L15-5) |
| 4 | The runner asks K05 alone. Nothing measures K09 by itself (HLD 2), for example whether a search finds the right passages; an answer without them lacks its claims |
| 5 | Tools and types of actions have numbers only from the guardians (K20): K11, which knows them too, does not count its refusals yet (2.1) |
| 5 | Estimates are not compared with durations, and neither are retries. A component sees only its own entries in the evidence chain (K13 LLD 5.1), so K15 cannot read `t.step`. The crossing that takes a step knows both numbers and would have to measure them. Plans that failed: `k02.task-plan.closed` names the agent, but K02 has no task plans yet, so nobody publishes it |
