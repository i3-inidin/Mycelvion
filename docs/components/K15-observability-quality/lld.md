# K15 Observability and quality: low-level design

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.2 (plan estimates, [ADR-0020](../../decisions/ADR-0020.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k15-quality.openapi.yaml`](../../../contracts/k15-quality.openapi.yaml), [`k15-events.asyncapi.yaml`](../../../contracts/k15-events.asyncapi.yaml) |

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
| Anomaly detector | Rates per agent, tool, action type; deviations | Go, reads Prometheus |

---

## 2. Telemetry rules

- **Allowed attributes:** component, operation, result class, error code, latency, sizes, model id, provider, task type, data class, area, agent pseudonym, run id, trace id.
- **Never:** question or answer text, passages, document titles, person pseudonyms, e-mail addresses, tokens, IP addresses of end users.
- The collector drops any attribute not on the allow-list and counts drops per source (a rising count is an alert to the component owner).
- Logs are JSON with the same allow-list; free-text messages are fixed strings from the code.
- Retention: metrics 13 months (downsampled), logs 30 days, traces 7 days.

---

## 3. Alerts (examples)

| Alert | Condition |
|---|---|
| Evidence gap | K13 heartbeat missing or `system.timestamp.gap` |
| Halt active | Any K14 halt, with scope |
| Crossing latency | K05 p95 above its target per question class (K05 LLD 6) for 15 min; K09 p95 > 2.5 s |
| Error budget | 5xx rate > 1 % for 10 min per component |
| Clock skew | > 1 s against NTP on any node |
| Certificate and key expiry | < 7 days for keys and external certificates; for K22 component certificates (24 h): renewal missed or revocation list older than the K22 LLD allows |
| Step token refusals | Crossings refuse step tokens (`t.step` with `refused`) above the baseline |
| Telemetry drops | Allow-list drops rising |
| Budget | Area budget at 90 % |

---

## 4. Quality measurement (ADR-0009)

- **Test sets** per installation: questions with expected claims (and their sources), expected abstentions, and rights cases (users who must not see certain answers). Versioned in the installation's GitOps repository; the demo data set ships with the product.
- **Runs:** nightly and after every update; the runner uses dedicated test identities (service persons in a test group) so that rights cases are real.
- **Metrics:** share of answers with evidence and status (target 100 %), correct abstentions (≥ 90 %), correct evidenced answers (≥ 80 % → ≥ 90 %), rights violations (0), evidence gaps (0), p95 latency per question class (first verified claim and complete answer, ADR-0040).
- **Regression:** a drop of more than 3 points or any rights violation raises `k15.quality.regression`; a rights violation also raises an incident for K21 and can trigger a K14 halt by rule.

---

## 5. Anomaly detection

Rates per agent, tool and action type (rejections at K03, K11 and K20, halts, errors) compared with a rolling baseline (7 days, same hour). Deviations above a threshold (default z ≥ 4 and at least 20 events) produce `k15.anomaly`, consumed by K21 (stage 2) and shown in operations dashboards. People are never a dimension.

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
