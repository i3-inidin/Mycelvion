# K15 Observability and quality: high-level design

| | |
|---|---|
| **Version** | 14 Dec 2026, draft 0.1 |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K15, 7.1, I-12; [ADR-0009](../../decisions/ADR-0009.md); [K18 LLD](../K18-keys-package-operations/lld.md) (operations), [K05 LLD](../K05-assistant/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K15 shows whether the platform works and whether its answers are good: tracing per request, metrics, logs without content, alerting, and measurement of the pilot targets (ADR-0009). Usage is evaluated only in aggregate.

## 2. Responsibility

- Traces, metrics and logs of all components via OpenTelemetry, **without content**.
- Alerts for operations (availability, latency, errors, halts, evidence gaps, clock skew).
- **Quality measurement:** nightly test-set runs against K05 and K09; pilot targets as dashboards.
- **Anomaly detection** for K21 and K14 (e.g. unusual rejection rates for an agent).
- Aggregated usage per task type; never per person.

## 3. Boundaries

- K15 is not evidence; the evidence chain (K13) is authoritative.
- K15 never stores prompts, answers, documents or personal data; identities appear only as agent pseudonyms or component names.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | OTLP endpoint for all components | OpenTelemetry Protocol |
| Provided | Quality runs and results, pilot target status | `k15.quality.v1` (OpenAPI) |
| Provided | Events: anomaly, quality regression | `k15.events.v1` (AsyncAPI) |
| Used | Questions to K05 and K09 for test sets | `k05.assistant.v1`, `k09.retrieval.v1` |
| Used | Events of K05, K10, K13, K14, K16 | their event contracts |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K15-D1 | **OpenTelemetry** everywhere; collector filters attributes against an allow-list | Standard; content cannot leak by accident |
| K15-D2 | **Grafana stack** (Prometheus or Mimir, Loki, Tempo, Grafana; AGPL-3.0 and Apache-2.0) shipped with the package; export to the customer's own monitoring optional | Runs at all three sites (I-20) |
| K15-D3 | **Quality runner** as an own Go service with versioned test sets | Pilot targets are acceptance criteria and must be reproducible |
| K15-D4 | **Minimum aggregation** of 5 people for any usage figure | I-12, co-determination |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Content in telemetry | Attribute allow-list in the collector; tests that inject markers and search for them |
| Monitoring used for performance control of people | No person dimension in metrics; aggregation minimum; K17 review role can inspect dashboards |
