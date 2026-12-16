# K04 Registry and marketplace: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.8 (tool outcome guarantee, ADR-0034; feature switch for people-related agents, ADR-0028; external allow-list contract; front agents and external allow-list; people-related agents, ADR-0026; personal agents, action type packages in app manifests) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k04-registry.openapi.yaml`](../../../contracts/k04-registry.openapi.yaml), [`k04-events.asyncapi.yaml`](../../../contracts/k04-events.asyncapi.yaml); Cedar actions `registry.manage`, `registry.admit` and entity `RegistryEntry` in [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema); action type `skill.publish` in [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml); evidence type `k04.admission` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  API[Registry API] --> DB[(Entries, versions,<br/>admissions, skills<br/>PostgreSQL)]
  API --> K03[K03: registry.manage / admit]
  CHK[Admission check<br/>in-memory index] --> DB
  K02[K02] --> CHK
  K03b[K03 step 5] --> CHK
  K10[K10] --> CHK
  K11[K11] --> CHK
  K11 -- skill.publish --> SK[Skill intake]
  SK --> DB
  EV[Event consumer] -- K12 withdrawn, K21 revalidate, K08 result --> DB
  DB --> PUB[Events + K13 evidence]
```

| Block | Task |
|---|---|
| Registry API | Entries, versions, reviews, admissions; every write checked by K03 and evidenced |
| Admission check | Index of active admissions per (subject, version, area), rebuilt from events; p99 ≤ 5 ms |
| Skill intake | Receives `skill.publish` from K11 (class A: verifies the action token itself with the K20 library guardian), validates the skill, stores it as a new version in state `proposed` or, if the scope is `personal`, `admitted` |
| Event consumer | K12 `entry.withdrawn` → withdraw skills; K21 consequence `revalidate` → state `revalidation`; K08 `revalidation.passed` → await confirmation |

---

## 2. Data model

| Entity | Fields |
|---|---|
| `entry` | id, kind (`agent`, `tool`, `skill`, `knowledge_space`, `model`, `app`, `workflow`), name, area (or `installation` for models), owner (person), responsible (person), purpose (catalogue id), risk class (`minimal`, `limited`, `high`), cost reference (K16), state (`active`, `retired`) |
| `version` | entry, semver, manifest (per kind, JSON), manifest hash, change note, created, created by, origin (`human`, `generated`, `marketplace`) |
| `admission` | id, version, area, state (`proposed`, `admitted`, `suspended`, `revalidation`, `expired`, `revoked`), limits, valid until, reviewer, decided, reason |
| `limits` | action types[], tools[], models[], data classes[], autonomy ceiling, max runtime, contacts[] (agents or agent kinds it may send requests to), rule of two profile (which of untrusted input, sensitive data, external effect the agent may combine; at most two, I-07) |
| `skill_meta` | version, scope (`personal`, `team`, `area`), expires, sources[], helpful, harmful |

Admission only restricts: K03 intersects `limits` with the person's rights and the delegation (I-16).

### 2.1 Manifests per kind

| Kind | Manifest |
|---|---|
| `agent` | model requirements, tools, skills, knowledge spaces, action types, autonomy wanted, rule of two profile, triggers (stage 2), test suite in K08; `personal: true` for an agent every person of the area may activate as their own instance (K01 LLD 2.7), admitted once for all instances; `organisational: true` for an agent bound to a K02 service account (ADR-0025), mutually exclusive with `personal`; `exposure: external` for a front agent (ADR-0027), which also publishes an agent card |
| `tool` | protocol (MCP, REST/OpenAPI, Microsoft Graph, SMTP), endpoint, tool class (A/B/C), action types offered, guardian, `outcome` (guarantee `idempotent`, `verifiable` or `unverifiable`, with `idempotency_header`, or `correlation_field` and `log_max_lag_s`; shown by K08 tests; `unverifiable` admits autonomy up to `supervised`, ADR-0034, K11 LLD 2.4) |
| `skill` | `SKILL.md` text (front matter `name`, `description`, then instructions), hash, tools referenced |
| `knowledge_space` | K09 space id, data class, writers |
| `model` | K10 catalogue id, provider, location, data classes, model card link |
| `app` | standard app connected via K07: system, K09 connectors, action types (product types, or an action type package of the installation, ADR-0023, admitted with the app), inbound event types, workflow templates |
| `workflow` | K07 workflow definition (steps, approvals, triggers), see [K07 LLD](../K07-workflows-apps/lld.md) |

### 2.2 Version rules

- A **patch** version (text, description) inherits the admission of the previous version, evidenced.
- A **minor or major** version, or any change of tools, action types, models, data classes or autonomy, needs a new admission.
- The previous admission stays until the new one is decided; at most one admitted version per (entry, area).

---

## 3. Admission flow

1. Owner registers a version (`registry.manage`).
2. Owner requests admission for an area with limits. For agents, K08 must report the test suite passed for this version.
3. Reviewer decides (`registry.admit`). K03 baseline forbids the owner and any agent; risk class `high` needs an explicit area rule.
   **People-related agents** (manifest `people_related: true`, ADR-0026) get risk class `high`, need the K17 review (K17 LLD 4) and the mandatory K08 cases. K04 refuses any agent manifest whose declared purpose or tools include ranking, scoring or assessing people, allocation by skill, behaviour or performance, per-person history statistics, or emotion inference (`k04.invalid.purpose`). These refusals are hard limits (H-01, H-05 of the K18 feature catalogue) and have no switch. Admitting a people-related agent at all additionally needs the switchable feature `people.availability-agents` to be on in the area (`k04.feature-off` otherwise; ADR-0028); when it is switched off, admitted entries stay admitted but K06 starts no sessions.
4. Decision is evidenced (`k04.admission`) and published (`k04.admission.changed`); caches in K02, K03, K10, K11 invalidate.
5. Admissions expire (default 12 months; `high` 6 months). K21 tracks the obligation 30 days before.

### 3.1 Check

`GET /v1/check?subject=…&version=…&area=…` returns `admitted`, the limits and a `max_age` of 60 s. Callers may cache up to `max_age`; events invalidate earlier.

### 3.2 Revalidation (stage 2)

K21 consequence `revalidate` → admission state `revalidation`: no new runtimes (K02), next step of running sessions refused (K03 step 5). K08 runs the suite plus the incident cases and reports; the responsible person confirms; the admission returns to `admitted`. Every change is evidenced.

### 3.3 Agent directory (stage 2, ADR-0022)

The internal address book of agents: which agents exist, for whom they act, what they answer, and which of them the caller may ask.

- **Entries** are listed agent deployments: the admitted agent (K04 entry and version), the person it acts for (K02 deployment `person`; for a personal assistant one entry per personal instance), a handle (K02 deployment `handle`), purpose, a short description and `accepts` (kinds of request it answers, e.g. scheduling). A personal agent is listed only when its person turns listing on in K01; area agents (e.g. an HR assistant) are listed by their responsible person. **Organisational agents** (agent manifest `organisational: true`, bound to a K02 service account, ADR-0025) are shown only to people on the account's user list and to agents whose person is on it.
- **Who may ask whom** is the intersection of three things: the caller's admission limit `contacts` (set by the reviewer), the K03 decision `agent.request` for the caller's person (default: listed, active agents of the installation; area rules may narrow it), and the receiver's inbound order or its person (K02 LLD part 2, 6.5).
- `GET /v1/directory` returns only entries the caller may ask, filtered by those rules. Being listed is no promise to answer.
- **External agents** (ADR-0027): each area keeps an allow-list of external agents (agent card URL, domain, signing key, highest data class to disclose; `/v1/areas/{area}/external-agents`, four eyes) that its agents may ask; the reviewer sets `contacts` to entries of that list. Front agents with `exposure: external` are not in the internal directory; their cards are published by K01.
- **Across areas** (ADR-0024): the directory covers listed agents of all areas of the installation; asking an agent of another area is allowed by the baseline exception, unless that area's rules switch it off. The request gives no rights in the other area.
- The directory is rebuilt from K04 admissions and K02 deployment events; a suspended agent or a revoked admission disappears within 10 s.

---

## 4. Skills

- Published by the K12 publisher as action `skill.publish` through K11: K03, rulebook (skill text is content), token, evidence.
- `personal` skills are admitted for their owner immediately; `team` and `area` skills need review like any version.
- **Area skills** (e.g. the company's writing rules or the new AI policy) are admitted **once** for all admitted agents of the area that declare the skill slot `area`; agents load the admitted version at session start. Because a skill is text only and never widens limits, this does not re-admit the agents; K08 runs a suite refresh in shadow (K08 LLD 6.1) and K04 withdraws the skill version if the refresh shows regressions.
- A skill is text only. Tools it mentions must be admitted for the agent separately; a skill never widens limits.
- K12 `entry.withdrawn` → all skill versions from that entry are `revoked`; agents load the previous admitted version or none.

---

## 5. Marketplace (stage 4)

Exports a version as a package: manifest, skill text, K08 test suite, signed with the installation's K18 key `k04.package`. Import validates the signature against a trusted publisher list and the schema, creates an entry with `origin=marketplace` and starts the normal admission. No data, admissions, sources or evidence travel.

---

## 6. Errors

| Code | Meaning |
|---|---|
| `k04.invalid.kind_not_enabled` | Kind not available in this build stage |
| `k04.invalid.manifest` | Manifest fails the kind's schema |
| `k04.invalid.purpose` | Manifest declares a purpose outside the boundary of ADR-0026 |
| `k04.conflict.version_exists` | Version already registered |
| `k04.forbidden.self_admission` | Owner tried to admit own entry (also K03 baseline) |
| `k04.conflict.revalidation_open` | Admission cannot be restored before K08 passes |

---

## 7. Operations and tests

Two instances, PostgreSQL (CloudNativePG); the check index is rebuilt from the database at start and kept current by events. Tests: admission check latency, cache invalidation in K03 ≤ 10 s, four-eyes (K03 test cases), version rules, revalidation end to end with K21 and K08, skill withdrawal, stage 1 kind restriction.

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L04-1 | Trusted publishers for the marketplace | Stage 4: INIDIN as first publisher; customers add their own |
| L04-2 | Mapping of risk class to EU AI Act categories | Risk class `high` when the agent's purpose falls under Annex III; K17 reviews the mapping |
