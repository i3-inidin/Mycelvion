# K12 Learning loop: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k12-experience.openapi.yaml`](../../../contracts/k12-experience.openapi.yaml) with [`k12-experience.schemas.yaml`](../../../contracts/k12-experience.schemas.yaml), [`k12-errors.yaml`](../../../contracts/k12-errors.yaml), [`k12-events.asyncapi.yaml`](../../../contracts/k12-events.asyncapi.yaml); evidence types `l.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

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
| Reporter | Counts unanswered questions, use of sources and feedback, never per person | 1 |
| Holder | Answers the data requests of K17 and ends retention | 1 |

Technology: Go; PostgreSQL (CloudNativePG), own database, separate from K09 and K13 (ADR-0008).

---

## 2. Data model

### 2.1 Run record (L1)

| Field | Content |
|---|---|
| run | Run ID (UUIDv7). Several components can record the same run, each what it saw |
| sender | Component that sent the record, from its certificate |
| area, agent | From the access token |
| principal | Pseudonym from the access token; the tables hold only a keyed hash of it (section 4) |
| task | Task type |
| parts | List of parts, each with `origin` (`agent_action`, `tool_response`, `user_feedback`, `target_reconciliation`, `content_read`), kind (step, tool call, error, correction, draft, outcome, passage), a code that says how it ended, and references: tool, passage, original, evidence entry |
| route | Access route (API, MCP, live, index) |
| feedback | Class, answer and time; the person's correction sealed under `k12.data` |
| outcome | `success`, `failure`, `corrected`, `abandoned`, `unknown` (set by L2) |
| tool_versions | Versions of tools used |

Content read is stored only as a reference: a part of kind `passage` with the ID of the passage, of the original or statement it belongs to, and the source as K09 names it. It never counts as a signal (I-10).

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

- Schema `personal`. A person has one data key, wrapped by their key ring `k12.user/<pseudonym>` (K18, user-bound), and one row per entry. Everything about an entry, also the customer it is for, is sealed with that key at the place of its ID, so rows cannot be exchanged. What a database administrator sees is a pseudonym, the number of entries and their times.
- **User-bound unwrap:** K18 unwraps only when the request carries an access token whose `sub` is that person (directly or via an agent with a delegation covering `personal.read`/`personal.write`), K18 LLD 4. Administrators and K12 itself cannot unwrap without such a token. K12 keeps no unwrapped key: every request opens the store anew and is in the journal of K18.
- The store of a request is always that of its token's `sub`. No operation names another person, so there is nothing to choose wrongly.
- Content: explicit instructions ("answer briefly"), preferences per customer or general, the person's own metrics per task type. An explicit instruction has the kind `preference`, the origin `instruction` and the status `reviewed`, because the person has said it themself; it does not expire.
- The person can list, change and delete every entry (K01 "My data"). A store holds at most 100 entries, because all of them can go into one question.
- **Ring creation:** on the person's first write K12 creates the ring `k12.user/<pseudonym>` in K18 with the person's token (K18 LLD 4.5); until then the person has no personal store and recall returns nothing.
- Erasure of the person: the rows are deleted (3.6), and K18 destroys the ring (destruction certificate), so that no backup can be read either.
- **After the destruction of a ring:** what a person adds between the erasure of their rows and the destruction of their ring by K17, or what a restore of K12 brings back, can never be opened again. When K18 says that the ring is destroyed (`k18.forbidden.destroyed`), and not only locked, K12 deletes this store: a list is empty, and the next entry begins a new store with a new ring. Every other refusal of K18 leaves the store as it is. The log has a warning without the person.
- The personal store has no area: it belongs to the person and moves with them (K02 LLD 3).

---

## 3. Flows

### 3.1 Record (stage 1)

1. At the end of a run, the crossing or assistant sends `POST /v1/runs` with parts and origins, on behalf of the person of the run. K12 rejects parts with an origin the sender cannot produce (`k12.forbidden.origin`):

   | Sender | Origins |
   |---|---|
   | K05, K06 | `agent_action`, `content_read` |
   | K09 | `tool_response`, `content_read` |
   | K10 | `tool_response` |
   | K11 | `tool_response`, `target_reconciliation` |

   `user_feedback` comes only through the feedback operation, and only `content_read` can be a passage. So nobody can turn content that was read into a signal by calling it something else.
2. K12 writes `l.recorded` to K13 (references only) and stores the record. A repeat with the same `Idempotency-Key` has the same entry and the same record.
3. Feedback from K05 (`POST /v1/runs/{run}/feedback`) adds a `user_feedback` part to K05's record of the run and writes `l.feedback`. A later feedback replaces an earlier one. The run must have been the person's own, and they must say it themself: what an agent sends for them is refused like a run that does not exist. The entry belongs to the run that is rated, not to that of the call, so a repeat with the same `Idempotency-Key` has the same entry in a later call as well (3.5).

### 3.2 Recall

`POST /v1/recall` with task type, context references (tool, customer reference) and the **levels** to look at returns:

1. The person's own entries (requires a token that can unwrap their ring), filtered by scope. K03 decides `personal.read` first; only then K12 asks K18 for the key.
2. From stage 2, shared entries with status `proven` or `reviewed` (only `reviewed` for effect classes `internal_write` and `external_effect`, 3.3.1) whose scope matches and that K03 allows for the principal (`read` on the entry's scope). In addition, an entry that carries evidence references is returned only if the principal may read **every** referenced K09 object now (K03 `DecideBatch`, as in K09 LLD 4.1). So a shared entry is never readable by more people than its sources; an entry is withheld silently, as hidden hits are in K09. Process patterns without content carry no evidence references and need only the scope check.
3. Conflicts resolved per HLD 4.2: binding requirements beat preferences, preferences beat recommendations, specific beats general. For the person's own entries this is the order of the answer: those for the customer before general ones, the newer before the older. K12 does not judge whether two texts contradict each other; where they do, the first one counts.

**What could not be looked up is said, never left out.** The caller names every level it wants. When K18 does not open the personal store, the answer has the completeness `partial` or `unavailable` and names each missing level with the error code, as K09 does for sources that did not answer. An empty list means "nothing is remembered" only in a complete answer. The assistant still answers, without preferences, and tells the person that their memory was not available; a failed call to K12 means the same. A level that this version does not have is named with `k12.unavailable.not_built`.

Recalled entries are references in K13 evidence of the caller (which entry was used, not its content, HLD K13). K12 writes no entry of its own about personal entries: the decision of K03 and the journal of K18 show that the store was opened, and by whom.

### 3.3 Evaluate, condense, promote (stage 2)

- **L2:** after a run, the evaluator waits for external signals (tool response, corrections, user decision, H5 reconciliation) up to 7 days and sets the outcome.
- **L3:** a model call (via K10, data class of the run) proposes lessons from the run's signal parts only; each lesson is matched to existing entries (confirm, contradict) or becomes a new `proposal` with the run as reference. The purpose `learn` ends at `confidential`, so no lesson is drawn from a run with a higher class: K03 allows no model for it. Signals and counters (L2, L4) need none and go on.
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

On `k09.original.deleted` and `k09.derivative.invalidated` (kind `statement`), K12 removes the references to the original or statement from run records, deletes the corrections people gave to those runs, because a correction can repeat what the answer quoted, and withdraws entries whose only support came from those runs. That a part of kind passage was there stays, so the reports remain right. If records were affected, K12 writes `l.deletion` before it changes them.

**A step that fails after its proof** is repeated until it succeeds, here and in 3.6. K13 takes the same entry for a repeat only when its run is the same as well, and refuses it in another one (K13 LLD 3.1). So `l.deletion` does not belong to the run of the attempt but to one of its own, which K12 works out from the step: its cause, its object or request, the records, in an erasure also the personal store, and the version of `l.deletion`. However often a step is repeated, it is proven once. The ID of this run has the form of a UUIDv7 whose time is zero.

Only an update between two attempts can give a step a second entry. K13 compares the version of the type too, so a new version gets another key and another run, and nothing is refused. The same goes for a step that a release before this rule has proven and not finished: its key did not have the version. Whoever counts deletions in the chain can count such a step twice; what is missing there is never the proof.

A nightly job compares against K09's deletion log: it applies again everything K09 has deleted since the comparison before the last one. The log names the statements that became invalid with each original, and they go as well. So a reference that arrives after the deletion of its original, e.g. with a record that its sender had to hold back, is gone after the next comparison, and a lost event is made up for. After a K09 restore, K12 receives the replayed deletions like new ones; when the log is shorter than what K12 has already seen, it is compared from the beginning. If no comparison has succeeded for two days, the health of the unit says so.

**A statement that was rejected or replaced is not deleted.** K09 keeps its text (K09 LLD 2.2), so I-09 asks for nothing here, and K12 keeps the reference and the correction. The correction can be the very reason why the statement was rejected, and the evaluation is to learn from it (3.3). To take out only the reference would be wrong: when the source of the statement is deleted later, K12 would not find the record any more, and a correction that repeats the deleted content would stay. As it is, the deletion log names every statement that was made from the deleted original, also one that had ended before, so the next comparison finds the record and takes out both.

What must not go on resting on an ended statement are learned entries. With them, from stage 2, K12 follows `k09.statement.changed` and asks K09 about all statements that its entries name (`POST /v1/references`, K09 LLD 3.4), and withdraws the entries whose only support has ended.

### 3.6 Data requests, legal holds and the end of retention

K12 is a holder of personal data (K17 LLD 2 and 3). What every holder does towards K17 it does with [`libs/go-privacy`](../../../libs/go-privacy/README.md) (K17 LLD 3.2): it follows `mycelvion.k17.requests`, keeps each request, works on it on its own account and confirms the result:

| Kind | What K12 does | Confirmation |
|---|---|---|
| Access | Offers the run records of the person to K17 under `GET /v1/data-requests/{request}/runs`; it finds them by computing the keyed hashes of the person. Of the personal store the export names only the number of entries: nobody but the person can open them, and K01 gives them to the person with `GET /v1/me/memory` | `done` with this address, or `nothing_held` |
| Erasure | Deletes the personal store. Run records stay as numbers for the reports: task type, route, day, and of each part origin, kind, code and source. Person, agent, run, time, every reference and the correction go, so that nobody can lead the rest back to the person | `done` with the evidence, or `nothing_held`. K17 then has K18 destroy the ring `k12.user` of the person |
| Rectification, objection | Nothing by itself: the person changes their own entries in K01, and run records are measurements. The data protection officer decides | `partial` with this note |

Not even the data protection officer gets the entries of a personal store: I-13 has no exception. An erasure goes in steps of 1,000 run records, and each step is proven with `l.deletion` before it counts.

**Legal holds** (K17 LLD 3.1): before K12 deletes something of a person, for a request, at the end of retention or after they have left, it asks K17. Data under a hold stays; a request is then confirmed with `refused_legal_hold` and completed when the hold is gone. Without an answer of K17 the data stays too, and the health of the unit says so. K17 answers for a pseudonym, but run records have only hashes. K12 therefore keeps the pseudonym of every hash once, sealed under `k12.data`, and opens it only for this question.

**End of retention:** every night at 02:00 UTC K12 deletes run records older than 13 months with their feedback, in steps of 1,000, each proven with `l.deletion` before it is done. What a service account has done, and the numbers that an erasure has left, belong to no person, so no legal hold can cover them. The pseudonyms behind the hashes and the hash key of a year go with the last record that used them. A night that fails is tried again every ten minutes; after two days the health of the unit says so.

**People who have left:** when K02 reports `k02.person.deprovisioned`, nobody can open the personal store any more. 30 days later K12 proves the end with `l.deletion`, has K18 destroy the ring and, when that is proven, deletes the store, unless K02 has reported the person as provisioned or active again by then. Their run records stay until the end of retention.

- **A note is only a reason to ask.** An event can come again after a newer one. K12 notes everybody of whom it hears that they left, with the latest time at which that became true at K02 (`time` of the event), and with the time at which it has last heard it, by its own clock. Only news from after the time at K02 takes the note away. So an old event can note somebody who is there again, but it can never make K12 forget somebody who has left.
- **K02 has the last word.** A destroyed ring cannot be restored. So after K17 has said that no legal hold covers the person, and before anything is proven or destroyed, K12 asks K02 how it stands with them (`getFacts`, purpose `system.deletions`):

| Answer of K02 | What K12 does |
|---|---|
| `deprovisioned` or `erased`, and `revoked_before` is more than 30 days ago | Ends the store |
| The same, but `revoked_before` is later: they came back and have left again | Nothing; it asks again the next night |
| `active` or `suspended` | Keeps the store and forgets that they had left, unless K02 has reported it anew meanwhile |
| It does not know the person | Destroys nothing and goes on. In the same night K12 compares everybody (below), and the health of the unit says how many people that are |
| Anything else that is not clear: another state, not since when, or since a time that has not come yet | Destroys nothing and asks again every ten minutes. The stores of others are not held up |
| An error, a refusal or no answer | Destroys nothing and asks again every ten minutes |

- **The store goes last.** K18 can accept the end of a ring and only lock it, because its key store does not answer, or destroy it while K13 does not answer. If K18 is then put back to a backup from before, it finds only in the evidence chain that the ring has to go again, and otherwise the one who asked has to ask again (K18 LLD 6.2). So K12 deletes the store, and with it the note, only when the certificate names its entry in the chain (`evidence`). Until then it repeats the whole step every ten minutes, with the same process: K18 returns the same certificate, and `l.deletion` is written once (3.5). The stores of others are not held up.
- **A key that K18 does not know** proves nothing. Every store had a ring, and for one that is destroyed K18 has a certificate. So a restore has lost it, and a later backup can bring it back (K18 LLD 6.2, L18-10). Nobody would have it destroyed then: the evidence chain has no entry about its end, and the note would be gone with the store. That the time of the person is over changes nothing. So their store and the note stay as well.
  - K12 sees it by the refusal `k18.invalid.not_found`, or by a certificate whose `versions` do not name the version of the key of this store (`personal.store.key`). The second happens when the person had come back after an earlier end of their ring, and K18 knows only the ring from before.
  - Such a store does not hold up the night, because that can stay so for long and must not hide that something else fails. K12 asks again the next night. The health of the unit says at once how many stores it is (`lost rings`).
  - If a later backup brings the key back, K12 has it destroyed with the same process the next night. If there is none, an administrator deletes the row, as for everybody else.

Somebody can come back between the answer of K02 and the end of their store, also while it waits for the proof of K18. Their ring is destroyed then, but the note is gone and the store stays, closed for good; it goes with their next request (2.3). For that deletion K12 writes no entry of its own: the entry `k18.key.destroyed` of K18 is the proof, because with the ring everything in the store was lost already.

The 30 days count from the latest of three times: when K12 has last heard that the person left, by its own clock; when that became true, by the event; and `revoked_before`. Only when all are long enough ago does the store end. The last two come from the clock of K02. So a clock that is behind shortens nothing, and neither does a K02 that knows only of an earlier time after a restore.

In the last two cases of the table the log says why at once, and after two days the health of the unit says that the end of retention was not reached.

- **Once a week K12 looks for whoever it has missed.** The event can be missing after a restore of K12, after an outage that is longer than the seven days for which the transport keeps events, or because the store was first written just after its person had left. With the first night after a start, and then every seven days, K12 therefore asks K02 about everybody with a personal store, and notes whoever K02 calls `deprovisioned` or `erased`. Nothing is destroyed for that alone. The 30 days begin with this note and not with `revoked_before`: after a restore K02 can be wrong about somebody who is there, and it has that time to know better. So such a store can stay longer than 30 days, but never for good. A note with a time that has not come yet, because a clock was ahead when the person left, would wait for that time without anybody knowing. The comparison therefore treats it like no note and sets it to now. People of whom K02 knows nothing, or nothing clear, are counted. The health of the unit has the number, and as long as there are any, the comparison takes place every night. A night that is tried again because of something else does not ask about everybody once more.

---

## 4. Privacy and co-determination

- No report or API returns per-person metrics to anyone but the person (I-12).
- Shared tables contain per-area keyed hashes instead of pseudonyms: HMAC-SHA-256 over the pseudonym with a random key for each area and calendar year. K12 makes the key and keeps it sealed under a data key of `k12.data` (K18 has no operation for keyed hashes). In memory it is read again every five minutes, so K12 loses it soon after K18 refuses it. The hashes of a person in two areas or two years have nothing in common, which breaks long-term linkability.
- Counting "distinct principals" uses the keyed hashes. Over a change of year a person has two of them, so what counts is the largest number within one year: never more people than there were.
- The co-determination review role (K17) can inspect the entry types, counters and rules, not individual records.

### 4.1 Reports

`GET /v1/reports/runs` counts the runs of an area per task type, in whole days of at most 13 months:

| By | Shows |
|---|---|
| `outcome` | How runs ended for the assistant: answered, unavailable, or abstained with the reason. The abstentions are the unanswered questions |
| `source` | How many runs used content of a source |
| `feedback` | What people said about answers, by class |

Who sets up the knowledge of an area sees them (K03 action `knowledge.manage` on the `KnowledgeScope` `area/<area>`), because they show where a source is missing or unused. The report has numbers only: no question, no answer, no passage and no person.

No row stands for fewer than five people, as in K16 (K16 LLD 4). Rows with too few go into `other`; as long as `other` has too few, the next smallest row joins it. When too few people are behind all of it, nothing is shown and `withheld` says so. An installation may raise the number (`REPORT_PEOPLE`), never lower it.

---

## 5. Operations and failure cases

| Item | Value |
|---|---|
| Record throughput | ≥ 200 runs/s |
| Recall latency | p95 ≤ 100 ms |
| K18 unreachable | A recall says that the personal store was not available (3.2); the assistant still answers and passes that on. Reading, adding and changing own entries halts; deleting one works. Recording continues with the hash keys the unit already has. What needs sealing halts: a correction, the first record of an area in a year and the first record of a person in it |
| K03 unreachable | Recall, personal memory and reports halt; recording continues |
| K13 unreachable | Recording halts (I-03); callers buffer up to 5 min |
| K09 unreachable | Deletions wait; the health of the unit says when the last comparison is older than two days |
| K17 unreachable | Data requests wait; nothing personal is deleted |
| K02 gives no clear answer | No personal store of somebody who has left is destroyed (3.6); everything else goes on |
| Retention | Run records 13 months; entries until expiry or withdrawal; personal entries until the person deletes them |

---

## 6. Tests

Origin enforcement (content read never counts), reader frame (a shared entry is withheld from a principal who cannot read one of its sources), promotion thresholds with synthetic runs, demotion on tool version change, expiry, user-bound encryption (an administrator token cannot read the personal store), a store whose ring is destroyed or only locked, a recall while K18 does not answer, deletion propagation, erasure and access requests, legal holds, people who have left (an old event after their return; a process that comes late; K02 says that they are there, have just left again, or nothing clear; K02 does not know them, or does not answer; an event that never came; a ring that is only locked, or whose end the evidence chain does not have yet, or that K18 has lost, as a whole or only its newest version), no per-person data in shared tables or reports.

---

## 7. Open points

| No. | Point | Proposal |
|---|---|---|
| L12-1 | Comparison "with vs. without entry" | A/B per task type in stage 3 where volume allows |
| L12-2 | Consent flow for moving content up | Explicit prompt in K01 per entry; default no |
| L12-3 | Skill format in K04 | Defined in the K04 LLD |
| L12-4 | K09 names only the standard of a source in its answers, so the use of sources is counted per standard | K09 adds the name of the source to the evidence it returns; K05 passes it on |
| L12-5 | The person's own metrics per task type (2.3) | What they hold and who shows them is decided with the first use in K01 |
| L12-7 | The personal store of somebody whom K02 will never know again stays for good. Nobody can open it, but it is still personal data, and K17 opens requests only about people whom K02 knows (K17 LLD 3, L17-17) | To be confirmed: the data protection officer ends it with a second person, never an administrator, and never K12 by itself. The proposal is below |

**L12-7, proposal in detail:**

- **A kind of request of its own in K17, not an erasure.** An erasure goes to every holder and to all areas, and destroys the rings `k02.order`, `k12.user` and `k13.person` (K17 LLD 3.3, 3.4). This request goes to K12 alone and destroys only `k12.user`. What other components have under the same pseudonym stays; whether they need the same is open.
- **First it is ruled out that K02 is too old.** Whoever opens the request says that K02 was not put back from a backup, or that the state in which it knew the person cannot be restored any more. K17 takes a pseudonym only if K12 has just named it as unknown to K02. It asks K02 itself when the request is opened and again when it is confirmed, and K12 asks right before the end. As soon as K02 knows the person, the request ends and nothing is destroyed.
- **Every area can see the list.** A personal store has no area, and K02 cannot name one. So whoever has `privacy.manage` in any area sees these pseudonyms in K01 and nothing else of the stores, just as every area can open requests for people who have left (K17 LLD, L17-9).
- **A second person confirms, never the one who has opened it.** No erasure needs that so far, but here nobody can check who the person is. Many organisations have only one data protection officer, so somebody with `legal-hold.manage` can confirm as well.
- **Legal holds.** One that is already in force counts as always. Nobody can place a new one on such a pseudonym, because K02 must know the people in a hold (K17 LLD 3.1). So whoever confirms also says that no legal claim needs the store; that is a further reason for somebody with `legal-hold.manage`.

---

## 8. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| Everything in stage 1 | Run records and feedback (3.1), the personal store (2.3), recalling from it (3.2), the deletions of K09 (3.5), the requests of people, the end of retention and people who have left (3.6) and the reports (4.1) are built; every other operation answers `not_built` | Built next, in small steps |
| K12 destroys the personal store only of somebody who is really gone (3.6) | After a restore of its database, K02 can call somebody `deprovisioned` who has returned since the backup, with an old `revoked_before`. This is dangerous above all when K02 and K12 are put back together: the old note of K12 and the old answer of K02 agree, and K12 begins its first night right at its start | Open until K02 refuses to answer after a restore before it has compared its people. K12 treats such a refusal like every other one: it destroys nothing. **Until then K12 may be started after a restore only when K02 has finished its first complete comparison with the IDM** |
