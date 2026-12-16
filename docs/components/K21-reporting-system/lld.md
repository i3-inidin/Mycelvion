# K21 Reporting system: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.4 (unknown outcomes, ADR-0034; voice line signals, ADR-0029; plan failures, [ADR-0020](../../decisions/ADR-0020.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k21-incidents.openapi.yaml`](../../../contracts/k21-incidents.openapi.yaml), [`k21-report.asyncapi.yaml`](../../../contracts/k21-report.asyncapi.yaml); evidence type `k21.incident` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Signals

| Source | Signal | Default severity |
|---|---|---|
| K11 observer | Action in target without receipt | critical |
| K11 observer | Content hash mismatch | critical |
| K20 | Probe failed | critical |
| K20 | Block (prohibition) | medium; high if repeated ≥ 3 in 24 h for one agent |
| K11 | Content rejected by rulebook | low; medium if repeated |
| K11 | Unresolved execution | medium |
| K11 | Execution resolved as `unknown` (ADR-0034) | medium (to the run's principal and the tool owner) |
| K02 | Task plan closed after a second failure of a step | low; medium if repeated ≥ 3 in 24 h for one agent |
| K02, crossings | Plan refused, or step token refused for a step outside the plan (`t.step` with `refused`, `step_mismatch`) | medium; high if repeated for one agent version |
| K02 | Standing order ended because its signer left or the key was revoked | low (to the agent's responsible person, without personal details) |
| K02 | Agent orphaned: owner or responsible person inactive (K02 LLD 6.5); obligation to reassign before the grace period ends | medium (to area administrators); high when the grace period ends |
| K02 | IDM trust anchor changed without an administrator action | critical |
| K02 reconciler | Mapped IDM group disappeared; standing orders group and Exchange scope differ | high; medium |
| K15 | Anomaly (z ≥ 4) for an agent or tool | medium |
| K01 front | Request spike per domain or channel, repeated code lockouts, cost cap reached, partner key failures (ADR-0027); call spikes per line or caller hash, voice line transfer list or fallback changed (ADR-0029) | medium; high if a front agent is affected for more than 15 min |
| K15 | Quality regression with rights violation | critical |
| K12 | Recurring tool failure | low (to tool owner) |
| K21 itself | Obligation past deadline (e.g. delegation review overdue, unresolved older than 24 h, incident not acknowledged) | medium |
| Direct report | Person reports agent behaviour via K01 | medium |

---

## 2. Processing

1. **Normalise** each signal to (source, kind, agent, tool, action type, area, evidence references, time).
2. **Group** into an open incident with the same agent or tool and kind within a window (default 24 h), else open a new one.
3. **Severity** from the rule; escalate when counts cross thresholds.
4. **Responsibility:** agent → owner and responsible person (K02); tool → tool owner (K04); platform → operations.
5. **Consequences** per rule:

| Consequence | Effect |
|---|---|
| `notify` | Message to the responsible people via K01 (web, Teams) |
| `revalidate` | K04 sets the agent's admission to `revalidation`; K08 runs the agent's test suite plus the incident's cases; admission returns only when they pass and the responsible person confirms |
| `halt` | K14 halt with scope agent, tool or action type (never installation by rule) |

6. **Close** with a resolution (fixed, false positive, accepted risk) by the responsible person; evidenced.

---

## 3. Data model

| Entity | Fields |
|---|---|
| `signal` | id, source, kind, agent, tool, action type, area, evidence refs, time |
| `incident` | id, kind, severity, agent, tool, state (`open`, `acknowledged`, `revalidating`, `closed`), consequences taken, owners, opened, closed, resolution |
| `rule` | id, version, signal pattern, threshold, window, severity, consequences, state (`shadow`, `active`) |
| `obligation` | id, kind, subject, due, state |

No field holds a person as the subject of an incident; principals appear only inside linked evidence references.

---

## 4. Operations and tests

Single deployment with 2 instances (leader-elected processing), PostgreSQL. Tests: grouping and escalation, each consequence end to end (K14 halt, K04 revalidation block, notification), shadow rules, no person dimension in any API response.

---

## 5. Open points

| No. | Point | Proposal |
|---|---|---|
| L21-1 | External incident tools (e.g. ticket systems) | Export via webhook in stage 3 |
| L21-2 | Reporting to authorities for serious incidents (EU AI Act Art. 73 for high-risk systems) | K21 provides the incident record; the decision to report is the customer's |
