# K12 Learning loop: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.3 (thresholds by effect class, ADR-0039; personal key ring created on first write, 2.3) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k12-experience.openapi.yaml`](../../../contracts/k12-experience.openapi.yaml), [`k12-events.asyncapi.yaml`](../../../contracts/k12-events.asyncapi.yaml); evidence types `l.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

| Building block | Task | Stage |
|---|---|---|
| Recorder | Accepts run records from K05, K06, K09–K11; validates origin tags | 1 |
| Personal store | The person's instructions and preferences; envelope encryption with a user-bound key | 1 |
| Recall | Returns entries applicable to a task for a principal (personal + released shared entries) | 1 (personal), 2 (shared) |
| Evaluator | L2: assigns outcome from external signals after a run completes | 2 |
| Condenser | L3: maps a run's lessons to new or existing entries, as proposals | 2 |
| Promoter | L4: counters, promotion, demotion, expiry (ADR-0010) | 2 |
| Publisher | L5: statements to K09, skills to K04, via K11 actions | 3 |
| Monitor | L6: effect per entry, withdrawal, failure reports to tool owners | 3–4 |
| Deletion handler | Removes entries derived from deleted originals (I-09) | 1 |

Technology: Go; PostgreSQL (CloudNativePG), own database, separate from K09 and K13 (ADR-0008).

---

## 2. Data model

### 2.1 Run record (L1)

| Field | Content |
|---|---|
| run | Run ID (UUIDv7) |
| principal | Pseudonym; in the shared tables replaced by a per-area keyed hash (pseudonymised, not linkable across areas) |
| agent | Agent pseudonym, if any |
| task | Task type |
| parts | List of parts, each with `origin` (`agent_action`, `tool_response`, `user_feedback`, `target_reconciliation`, `content_read`), kind (step, tool call, error, correction, draft, outcome) and reference (evidence, passage, tool, error code) |
| route | Access route (API, MCP, live, index) |
| outcome | `success`, `failure`, `corrected`, `abandoned`, `unknown` (set by L2) |
| tool_versions | Versions of tools used |

Content read is stored only as a reference (`content_read` part with passage ID), never as text, and never counts as a signal (I-10).

### 2.2 Experience entry

| Field | Content |
|---|---|
| id, level | `organisation`, `team`, `user_customer`, `user_general` (HLD 4.2) |
| scope | Area, tool, customer reference, group |
| kind | `procedure`, `fact`, `failure`, `preference` |
| text | Short, without personal data of third parties |
| status | `proposal`, `proven`, `reviewed`, `withdrawn`, `expired` |
| origin | Always `generated` for system-made entries; `instruction` for explicit user instructions |
| tool_version | Version the entry is bound to |
| counters | successes, failures, distinct principals, distinct days, helpful, harmful |
| runs, evidence | References (for provenance, deletion and the reader frame) |
| expires | Last confirmation + 90 days (ADR-0010) |

### 2.3 Personal store

- Schema `personal`, one row set per person (pseudonym), each row encrypted with a data key wrapped by the person's key ring `k12.user/<pseudonym>` (K18, user-bound).
- **User-bound unwrap:** K18 unwraps only when the request carries an access token whose `sub` is that person (directly or via an agent with a delegation covering `personal.read`/`personal.write`), K18 LLD 4. Administrators and K12 itself cannot unwrap without such a token.
- Content: explicit instructions ("answer briefly"), preferences per customer or general, the person's own metrics per task type.
- The person can list, change and delete every entry (K01 "My data").
- **Ring creation:** on the person's first write K12 creates the ring `k12.user/<pseudonym>` in K18 with the person's token (K18 LLD 4.5); until then the person has no personal store and recall returns nothing.
- Erasure of the person: K18 destroys the ring (destruction certificate); rows become unreadable.

---

## 3. Flows

### 3.1 Record (stage 1)

1. At the end of a run, the crossing or assistant sends `POST /v1/runs` with parts and origins. K12 rejects parts with an origin the sender cannot produce (e.g. K09 cannot send `user_feedback`).
2. K12 writes `l.recorded` to K13 (references only) and stores the record.
3. Feedback from K05 (`POST /v1/runs/{run}/feedback`) adds a `user_feedback` part and writes `l.feedback`.

### 3.2 Recall

`POST /v1/recall` with task type and context references (tool, customer reference) returns:

1. The person's own entries (requires a token that can unwrap their ring), filtered by scope.
2. From stage 2, shared entries with status `proven` or `reviewed` (only `reviewed` for effect classes `internal_write` and `external_effect`, 3.3.1) whose scope matches and that K03 allows for the principal (`read` on the entry's scope). In addition, an entry that carries evidence references is returned only if the principal may read **every** referenced K09 object now (K03 `DecideBatch`, as in K09 LLD 4.1). So a shared entry is never readable by more people than its sources; an entry is withheld silently, as hidden hits are in K09. Process patterns without content carry no evidence references and need only the scope check.
3. Conflicts resolved per HLD 4.2: binding requirements beat preferences, preferences beat recommendations, specific beats general.

Recalled entries are references in K13 evidence of the caller (which entry was used, not its content, HLD K13).

### 3.3 Evaluate, condense, promote (stage 2)

- **L2:** after a run, the evaluator waits for external signals (tool response, corrections, user decision, H5 reconciliation) up to 7 days and sets the outcome.
- **L3:** a model call (via K10, data class of the run) proposes lessons from the run's signal parts only; each lesson is matched to existing entries (confirm, contradict) or becomes a new `proposal` with the run as reference.
- **L4:** counters per entry; `proven` when the thresholds of its effect class are met and the success rate is above the comparison without the entry where measurable; back to `proposal` after the failures of its class or a new tool version; `expired` after its class's period without confirmation (3.3.1).
- **Moving up levels:** user entries never move up by themselves; patterns without content move up automatically; content moves up only with the user's consent (HLD 4.2). Private stores are never compared with each other.

#### 3.3.1 Thresholds by effect class

A shared entry's thresholds depend on what it can steer, not on how often it is right. K12 sets the **effect class** when the entry is created and raises it, never lowers it, when its scope or the tool's manifest changes:

- `answer`: the entry has no tool in its scope, or its tool offers only action types of mode `read` (K11 LLD 2.1). It shapes answers, retrieval or formatting.
- `internal_write`: the tool offers an action type of mode `write`, `change` or `delete` whose target is inside the organisation.
- `external_effect`: the tool offers an action type whose target is outside the organisation (such as `mail.send` to external recipients or `payment.create`), its outcome guarantee is `unverifiable` (ADR-0034), or its K04 risk class is `high`.

| Effect class | `proven` when | Review before use | Back to `proposal` after | `expired` after |
|---|---|---|---|---|
| `answer` | ≥ 5 successes, ≥ 3 distinct principals, ≥ 3 distinct days | none | 2 failures | 90 days |
| `internal_write` | ≥ 10 successes, ≥ 5 distinct principals, ≥ 7 distinct days | `reviewed` by the tool or knowledge owner | 1 failure | 60 days |
| `external_effect` | ≥ 20 successes, ≥ 8 distinct principals, ≥ 14 distinct days | `reviewed` by the tool owner and a second reviewer who is not the owner (four eyes) | 1 failure | 30 days |

An installation may raise these values, never lower them. Entries of class `internal_write` and `external_effect` are recalled for a run only in status `reviewed`. A failure is any outcome the evaluator marks as failed, a harmful vote, or an `unknown` execution that a person resolves as wrong (K11 LLD 2.4).

### 3.4 Publish, measure, recall (stage 3–4)

- Facts → K09 statements (`origin=generated`, status `proven`); procedures → K04 skills (versioned). Both are **actions** through K11, so they pass K03, the rulebook and evidence.
- Each entry has helpful/harmful counters; entries that do not help expire; a wrong entry is withdrawn everywhere (event `k12.entry.withdrawn`, K09 statement invalidated, K04 skill withdrawn).
- Recurring failures with one tool go to the tool owner (K21 from stage 2).

### 3.5 Deletion (I-09)

On `k09.original.deleted` and `k09.derivative.invalidated`, K12 removes evidence references from run records and withdraws entries whose only support came from those runs. A nightly job compares against K09's deletion log. After a K09 restore, K12 receives the replayed deletions like new ones.

---

## 4. Privacy and co-determination

- No report or API returns per-person metrics to anyone but the person (I-12).
- Shared tables contain per-area keyed hashes instead of pseudonyms; the key is held by K12 in K18 (`k12.data`) and rotated yearly, which breaks long-term linkability.
- Counting "distinct principals" uses the keyed hashes.
- The co-determination review role (K17) can inspect the entry types, counters and rules, not individual records.

---

## 5. Operations and failure cases

| Item | Value |
|---|---|
| Record throughput | ≥ 200 runs/s |
| Recall latency | p95 ≤ 100 ms |
| K18 unreachable | Personal recall returns nothing (the assistant still answers); recording continues |
| K13 unreachable | Recording halts (I-03); callers buffer up to 5 min |
| Retention | Run records 13 months; entries until expiry or withdrawal |

---

## 6. Tests

Origin enforcement (content read never counts), reader frame (a shared entry is withheld from a principal who cannot read one of its sources), promotion thresholds with synthetic runs, demotion on tool version change, expiry, user-bound encryption (an administrator token cannot read the personal store), deletion propagation, no per-person data in shared tables or reports.

---

## 7. Open points

| No. | Point | Proposal |
|---|---|---|
| L12-1 | Comparison "with vs. without entry" | A/B per task type in stage 3 where volume allows |
| L12-2 | Consent flow for moving content up | Explicit prompt in K01 per entry; default no |
| L12-3 | Skill format in K04 | Defined in the K04 LLD |
