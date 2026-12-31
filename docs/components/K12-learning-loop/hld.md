# K12 Learning loop: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.2 (interfaces 4) |
| **Build stage** | 1 (L1 record, personal memory); 2–4 (L2–L6) |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K12, 3.4, 4.1–4.3, I-09, I-10, I-11, I-12, I-13, I-14; [ADR-0008](../../decisions/ADR-0008.md), [ADR-0010](../../decisions/ADR-0010.md); analysis 4.6 (Mnemosarch patterns for K12); [K09 LLD](../K09-knowledge-layer/lld.md), [K18 LLD](../K18-keys-package-operations/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K12 lets the platform get better from use **without learning about people and without learning from content read**. It records runs, evaluates them by external signals, condenses experience into entries with status, promotes them only under strict conditions, and keeps each person's own memory private to them.

## 2. Responsibility

- **L1 record** (stage 1): per run, task, evidence used (references), tools, route, error codes, steps, corrections, outcome, feedback; each part marked with its origin (agent action, tool response, user feedback, content read).
- **Personal memory** (stage 1): explicit instructions and preferences of a person, readable only by the person and agents acting for them (I-13).
- **L2 evaluate, L3 condense, L4 review** (stage 2–3): external signals only; levels organisation, team, user-per-customer, user-general; status proposal → proven.
- **L5 publish** (stage 3): facts as statements to K09, procedures as skills to K04, as actions (K11).
- **L6 measure and recall** (stage 3–4): effect per entry, expiry, withdrawal everywhere.
- **Deletion** of everything derived from deleted originals (I-09).

## 3. Boundaries

- K12 never uses content read as a learning signal (I-10); content read appears only as a reference.
- K12 never evaluates people (I-12); per-person metrics stay in the personal store and move up only aggregated per task type.
- K12 does not change model weights (I-14).
- Shared knowledge never comes from a single run (I-11).
- K12 has its own pseudonymised store, separate from K09 and K13 (ADR-0008).

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Record, recall, personal memory, feedback, review | `k12.experience.v1` (OpenAPI) |
| Provided | Events: entry promoted, demoted, withdrawn | `k12.events.v1` (AsyncAPI) |
| Used | Deletions | `k09.events.v1`, `k09.retrieval.v1` |
| Used | Statements (publish) | `k09.retrieval.v1`, later via K11 |
| Used | User-bound keys | `k18.key-service.v1` |
| Used | Data requests, legal holds | `k17.events.v1`, `k17.privacy.v1` |
| Used | People who have left | `k02.events.v1`, `k02.identity.v1` (`getFacts`) |
| Used | Evidence | `k13.evidence.v1` |
| Used | Decisions | `k03.decision.v1` |

Run records and feedback come in through `k12.experience.v1` (LLD 3.1). K12 does not follow the events of K05: they name neither the person nor what an answer rests on, and K05 sends both with its records.

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K12-D1 | **Own service in Go**, PostgreSQL with pseudonymised tables; personal store as separate schema with per-user envelope encryption (`k12.user` ring, user-bound) | ADR-0008, I-13: even administrators cannot read it |
| K12-D2 | **Origin tag on every recorded part**; only `agent_action`, `tool_response`, `user_feedback`, `target_reconciliation` count as signals | I-10 is enforced by data model, not convention |
| K12-D3 | **Promotion by counters, by effect class** (ADR-0010, ADR-0039): an entry that only shapes answers is proven after 5 successes from 3 principals on 3 days, demoted after 2 failures or a new tool version, expired after 90 days; entries that steer internal writes or external effects need higher counts, a review (four eyes for external effects), demote after 1 failure and expire after 60 or 30 days (LLD 3.3.1) | Values may only be raised per area, never lowered |
| K12-D4 | **Entries are references, not copies**: an entry names its runs and evidence, so deletions propagate | I-09 |
| K12-D5 | Stage 1 implements only L1 and personal memory; the rest is designed now but built later | Build order |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Learning leaks personal behaviour | Personal store separate and encrypted; moving up only with consent and only patterns without content |
| Poisoning through crafted runs | External signals only, several principals and days, review for entries controlling writes |
| Stale or wrong entries | Expiry, demotion, withdrawal everywhere, failure entries |
| Deleted sources remain in memory | Event-driven deletion plus nightly check against K09's deletion log |
