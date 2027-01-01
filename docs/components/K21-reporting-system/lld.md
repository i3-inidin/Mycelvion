# K21 Reporting system: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k21-configuration.schema.yaml`](../../../contracts/k21-configuration.schema.yaml), [`k21-incidents.openapi.yaml`](../../../contracts/k21-incidents.openapi.yaml) with [`k21-incidents.schemas.yaml`](../../../contracts/k21-incidents.schemas.yaml), [`k21-report.asyncapi.yaml`](../../../contracts/k21-report.asyncapi.yaml), [`k21-errors.yaml`](../../../contracts/k21-errors.yaml); evidence types `k21.incident`, `k21.rule` and `k21.erasure` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Signals

A component reports with its own events; K21 follows them (ADR-0036). A person reports through K01. The **kind** is the word under which rules, incidents and the evidence chain name a signal.

| Source | Signal | Kind | Event | Default severity |
|---|---|---|---|---|
| K11 observer | Action in the target without receipt | `action_without_receipt` | `k11.reconciliation.finding` | critical |
| K11 observer | Content hash mismatch | `content_mismatch` | the same | critical |
| K11 observer | Target action for an execution that a guardian blocked | `action_after_block` | the same | critical |
| K11 observer | Receipt without target action | `receipt_without_action` | the same | low; medium if repeated |
| K20 | Probe failed | `probe_failed` | `k20.probe.failed` | critical |
| K20 | Block (prohibition) | `guardian_block` | `k20.blocked` | medium; high if repeated |
| K11 | Content rejected by rulebook | `content_rejected` | `k11.content.rejected` | low; medium if repeated |
| K11 | Unresolved execution | `execution_unresolved` | `k11.execution.unresolved`, `pending` | medium |
| K11 | Execution resolved as `unknown` (ADR-0034) | `execution_unknown` | `k11.execution.unresolved`, `unknown` | medium (to the tool owner) |
| K02 | Task plan closed after a second failure of a step | `plan_failed` | `k02.task-plan.closed`, `failed` | low; medium if repeated |
| K02 | Plan refused; token asked for a step outside the plan | `plan_refused`, `step_refused` | `k02.finding` | medium; high if repeated |
| K05, K09, K10, K11 | Step token of an agent shown a second time or for another step (K02 LLD part 2, 4) | `step_refused` | `k05.step.refused`, `k09.step.refused`, `k10.step.refused`, `k11.step.refused` | medium; high if repeated |
| K02 | Standing order ended because its signer left or the key was revoked | `order_ended` | `k02.standing-order.ended` | low (to the agent's responsible person, without personal details) |
| K02 | Delegation ended because its review was missed | `review_missed` | `k02.delegation.revoked` | medium |
| K02 | Agent orphaned: owner or responsible person inactive (K02 LLD part 5, 1) | `agent_orphaned` | `k02.finding` | medium (to operations of the area and the other of the two) |
| K02 | The grace period ended without reassignment; the agent stops | `agent_grace_ended` | `k02.finding` | high |
| K02 | IDM trust anchor changed without an administrator action | `trust_anchor_changed` | `k02.finding` | critical |
| K02 reconciler | Mapped IDM group disappeared | `mapped_group_missing` | `k02.finding` | high |
| K02 reconciler | Standing orders group and Exchange scope differ | `standing_orders_scope_drift` | `k02.finding` | medium |
| K06 | A trigger paused because it started itself again and again (K06 LLD 5.2) | `trigger_loop` | `k06.trigger.paused`, `loop` | medium |
| K12 | Recurring tool failure | `tool_failure` | `k12.tool.recurring-failure` | low (to the tool owner) |
| K13 | The consistency proof of the evidence chain failed (K13 LLD 4.1) | `evidence_inconsistent` | `k13.halted`, `consistency` | critical |
| K15 | Anomaly (z ≥ 4) for an agent, a tool, an action type or a component | `anomaly` | `k15.anomaly` | medium |
| K15 | Quality regression with rights violation | `rights_violation` | `k15.quality.regression` | critical |
| K21 itself | Obligation past its day (2.3) | `obligation_missed` | | medium |
| K21 itself | A consequence could not be carried out (2) | `consequence_failed` | | critical |
| Direct report | Person reports via K01 the behaviour of an agent or a tool, or something wrong with a component of the platform, such as a suspected compromise of the CA (K22 LLD 8) | `reported` | `POST /v1/reports` | medium |
| K01 front (stage 3) | Request spike per domain or channel, repeated code lockouts, cost cap reached, partner key failures (ADR-0027); call spikes per line or caller hash, voice line transfer list or fallback changed (ADR-0029) | with stage 3 | with stage 3 | medium; high if a front agent is affected for more than 15 min |

"Repeated" means 3 signals about the same agent or tool within 24 h. The signals of a kind come from one component, except `step_refused`: K02 and every crossing notice it, and all their signals about an agent count together. All of this is data: the severities and thresholds are the rules that come with the product (2.1).

---

## 2. Processing

1. **Normalise** each signal to (source, kind, agent, tool, action type, area, run, codes, evidence references, time). The ID of the event is the ID of the signal, so one that comes twice counts once. What a source names in a form that no contract can carry is left out, and the code `unreadable.<part>` says so: the signal is more important than the name.
2. **Group** into an open incident of the same kind about the same agent; without an agent the same tool, then action type, then reference. An execution without a certain outcome is about its tool first, because the tool owner has to clear it up. The last signal must not be older than the grouping window (default 24 h), else a new incident opens. A closed incident takes no more signals.
3. **Severity** from the rules that apply (2.1): the highest counts, and it never goes down.
4. **Responsibility:** agent → owner and responsible person (K02); tool → owner and responsible person of its entry (K04); everything else → operations. If K02 or K04 cannot say, the incident opens all the same, says so, and K21 asks again; operations is told at once, the others as soon as they are known. A tool that several areas have is a matter of the people of all its entries, and its incident belongs to no area; an incident names at most 20 people, and operations is told then too.
5. **Consequences** per rule, each once per incident and target:

| Consequence | Effect | In force when |
|---|---|---|
| `notify` | K01 tells the responsible people (web, Teams); again when the severity rises | The event is with K01 |
| `revalidate` | K04 blocks the agent until K08 has tested it (2.2) | K04 reports the admission as `revalidation` |
| `halt` | K14 halt with scope agent, tool or action type (never installation by rule) | K14 has answered with the halt |

6. **Close** with a resolution (fixed, false positive, accepted risk) by the responsible person or operations; evidenced. Closing releases no halt: people do that at K14 (K14 LLD 3.4). The consequence has ended when K14 reports the release, and is in force again when K14 reports that the halt has returned.

**A consequence that fails** is itself an incident of the highest severity (`consequence_failed`), at the first failure, and the incident shows it as `failed` or still `requested`, never as done. Only a revalidation for which K04 has nothing to block leads to no incident of its own (2.2). If K14 does not answer, K21 repeats the order with the same idempotency key, so that it cannot become two halts: after a second at first, then at the latest every 10 seconds, because the platform goes on as soon as K14 is back. It stops when K14 answers, when the incident is closed, or after 24 h, when K14 forgets the key. An answer that says no (not allowed, too many halts, no target) is not repeated: a person decides.

**Error views.** An incident names the runs, error codes and evidence entries of its signals. From there K01 leads an administrator to the traces in K15 and the entries in K13 (ADR-0042); K21 has no error view of its own.

### 2.1 Rules

A rule says which signals (kind, optionally source, number within a time) give which severity and which consequences. The rules of the product carry the defaults of section 1. An installation changes them in its configuration (`k21.configuration.v1`, one JSON document that a unit reads at its start); a rule there with the ID of a product rule takes its place, and whatever the document leaves out has the value of the product. Every rule has a state:

- **active:** counts.
- **shadow:** K21 only notes on the incident that the rule would have applied. New rules for halts and revalidation begin like this; the product brings those for unproven actions and repeated blocks in this state.

The one halt that is active from the start is that of the action type after a failed probe (K20 LLD 4). A signal that no active rule covers still opens an incident, with severity low and without a consequence.

When a unit starts, it compares its rules with those in the database. A new or changed rule gets a new version, and `k21.rule` proves it before the rule counts. While K13 does not answer, the rules of before go on counting, and the health report says that others wait. The configuration of the unit that started last counts. The review role and administrators read all rules with their state and how often they applied (`GET /v1/rules`). A person can propose a rule (`POST /v1/rules`): it watches in shadow state until the configuration contains it.

A rule cannot halt what its signals never name, and nothing that K21 itself or a person reported leads to a halt or a revalidation. A unit with such a rule in its configuration does not start and says which one it is.

### 2.2 Revalidation

By rule, or because somebody who handles the incident asks for it. K04 takes an incident once for an admission (K04 LLD 3.2), so somebody can ask again only after it has failed:

1. K21 asks K02 which entry of the registry the agent has, and publishes `k21.incident.consequence` with `revalidate`, the agent and this entry. K04 sets the admission to `revalidation` (K04 LLD 3.2) and reports it with the ID of the incident, also when another incident has blocked the agent already. From then on the consequence is in force and the incident `revalidating`.
2. K08 gets the signals of the incident from K21 and runs the tests of the agent with them as cases (K08 LLD 6).
3. K21 notes the result. After a pass the responsible person confirms at K04; until then K21 keeps an obligation (2.3).
4. When K04 reports the admission as `admitted` again, or as withdrawn, the consequence has ended and the incident is `acknowledged`: people still close it.

If K04 does not report the block within 5 minutes, the revalidation counts as failed: the agent may still run. The same is true at once for an agent without an entry, because K04 cannot block it. A block that K04 reports later is in force all the same; when somebody has asked again by then, it counts for the last request.

K04 leaves two kinds of agents as they are (K04 LLD 3.2): one that is not admitted, for example because somebody has suspended it, for it does not run; and one that runs outside the platform, such as the AI client of a person, for K08 has no tests for it. K21 sees both in the check of K04 (K04 LLD 3.1), before it asks for the block and once more when the 5 minutes are over. The revalidation has failed then too, and the incident says why (`k21.conflict.not_admitted`, `k21.invalid.no_tests`), but that is no incident of its own. When K04 does not answer the check, K21 asks for the block all the same, and after 5 minutes the agent counts as one that may still run.

### 2.3 Obligations

Something that has to be done until a day. If it is not, K21 raises the signal `obligation_missed`.

| Obligation | Due | Met when |
|---|---|---|
| `acknowledge_incident` | critical 1 h, high 8 h, medium 72 h after opening; low never | The incident is acknowledged or closed |
| `resolve_execution` | 24 h after the execution became unresolved | K11 reports the outcome |
| `reassign_agent` | End of the grace period (K02) | K02 reports the reassignment |
| `renew_admission` | Last day of an admission; told 30 days before (K04 LLD 3) | K04 reports an admission that lasts longer, or that it was withdrawn or replaced |
| `confirm_revalidation` | 72 h after the pass | K04 reports the admission as admitted or withdrawn |
| `review_legal_hold` | 14 days after the review date of a legal hold (K17 LLD 3.1) | K17 reports that people have kept or released the hold |

An incident of the kinds `obligation_missed` and `consequence_failed` creates no further obligation. The times are part of the configuration. When the severity of an incident rises, the earlier day counts. What was missed stays `missed`, also when somebody does it later.

An obligation belongs to the people of the incident it follows from. `renew_admission` follows from none: when the time of the reminder has come, K21 asks K04 who answers for the entry then. An admission that has expired was not renewed in time, so its obligation is missed. `review_legal_hold` follows from none either. K21 does not know who may decide about a hold at K17, so operations of its area sees the obligation: the ID of the hold and the day, nothing about the case or the people. When K02 reports that an agent has other people, K21 asks who they are for every open incident of the agent, and tells them.

### 2.4 Who sees and does what

K03 decides about every incident and obligation (`incident.read`, `incident.manage`) with the area and those who answer for the agent or tool. By default these people handle their own incidents, the group `incident-admins` (operations) handles all of its area and the rules, and auditors read. An incident without an area belongs to the platform; it is decided with the person's own area. Agents never see incidents.

Everybody who is signed in may report. The answer does not say whether the agent or tool exists. A report about a component of the platform (`k01` to `k22`) is a matter of operations. Nobody is shown who reported something.

### 2.5 Data of people

An incident is about an agent or a tool. All the same K21 keeps the words of people, and incidents name those who answer for them, by their pseudonym. So K21 is a holder of personal data (K17 LLD 2, `k17.holders.v1`):

| What | Handed over (GDPR Art. 15) | After an erasure (Art. 17) |
|---|---|---|
| Reports of the person | The report with its words, the run it names and its incident | It counts on, without its words and without the person |
| Notes of the person on incidents | The note with its incident | Gone |
| Incidents for which the person answers, and such obligations if they follow from no incident | What it is about and its state, but not who else answers for it | The person is taken out. If nobody is left, the incident is a matter of operations |

K21 carries out what K17 asks as every holder does ([`libs/go-privacy`](../../../libs/go-privacy/README.md)):

- **Access.** K17 fetches the records with `exportIncidents`, 200 at a time, the oldest first.
- **Erasure.** It goes in steps of up to 200 reports, incidents and obligations. The entry `k21.erasure` names them and the request, not the person, and nothing of a step counts without it. An incident that somebody changes at this moment comes with a later step. The erasure is done when nothing names the person any more: no record, no message that waits to be sent, and no answer that K21 remembers for a repeat of the person's own requests.
- **Rectification and objection.** K21 corrects nothing by itself and leaves the decision to the data protection officer (`partial`): reports and notes stay as they were written, and who answers for an agent or a tool comes from K02 and K04.

The run that a report names stays, because it leads to what the agent did. Two things K21 cannot do:

- It does not find somebody whom others name in a report or a note, because it knows no names. K01 should ask people to name nobody there.
- An answer that it remembers for a repeat of somebody else's request can list the person among those who answer for the incident. It goes after 24 hours, together with the next change that anybody makes.

---

## 3. Data model

| Entity | Fields |
|---|---|
| `signal` | id, source, kind, agent, tool, action type, area, reference, run, codes, evidence refs, time, incident; for a direct report the reporter and the text |
| `incident` | id, kind, severity, agent, tool, action type, reference, area, state (`open`, `acknowledged`, `revalidating`, `closed`), owners, opened, last signal, acknowledged, closed, resolution, note with its author |
| `consequence` | id, incident, consequence, rule with version, scope, target, entry in the registry, state (`requested`, `done`, `failed`, `ended`), attempts, next attempt, error code, halt |
| `rule` | id, version, content, state (`shadow`, `active`, `retired`), origin, since |
| `obligation` | id, kind, reference, agent, tool, area, owners, incident, due, state (`open`, `met`, `missed`) |
| `admission` | entry in the registry, admission, end of its last day; for the obligation to renew it |

No field holds a person as the subject of an incident; principals appear only inside linked evidence references. K21 keeps the reporter of a direct report and the author of a note only for requests of these people about their own data (2.5) and shows them to nobody; who handled an incident is in the evidence chain.

---

## 4. Operations and tests

Single deployment with 2 instances and PostgreSQL. Both do the same: the event transport gives each event to one of them, and the database locks the group of a signal and a consequence that is being carried out, so no leader is needed. Tests: grouping and escalation, each consequence end to end (K14 halt, K04 revalidation block, notification), shadow rules, no person dimension in any API response, what every holder of personal data has to do, every failure of section 5.

---

## 5. Failure cases

| Failure | Behaviour |
|---|---|
| A changed rule cannot be proven | The rules of before go on counting (2.1); a request to add a rule halts |
| Database of K21 away | Requests halt. Events are not confirmed, so the transport gives them again; nothing is lost |
| Event transport away | Signals wait there. What K21 publishes waits in its outbox |
| K13 away | Incidents still open and halts are still ordered: they protect, and the entries wait in the outbox. Requests of people halt (`halted.evidence`); nothing of them takes effect without proof. An erasure waits |
| K17 away | An erasure waits, because nobody can say whether a legal hold keeps the data, and the health report says so. Nothing else needs K17 |
| K14 away | Section 2: incident at the first failure, the order is repeated with the same key |
| The whole installation is halted | K21 goes on: it checks no halts itself (K14 LLD 3.1), so it takes signals and reports. K03 decides nothing then, so nobody sees or changes an incident (L21-6) |
| K02 or K04 away | The incident opens without its owners, only operations sees it, and K21 asks again |
| K04 or K08 does not take a revalidation | 2.2: counts as failed after 5 minutes |
| K03 away | Nobody sees or changes an incident; the processing of signals goes on |

---

## 6. Open points

| No. | Point | Proposal |
|---|---|---|
| L21-1 | External incident tools (e.g. ticket systems) | Export via webhook in stage 3 |
| L21-2 | Reporting to authorities for serious incidents (EU AI Act Art. 73 for high-risk systems) | K21 provides the incident record; the decision to report is the customer's |
| L21-3 | K01 takes step tokens too, for disclosures and deliveries (K02 LLD part 2, 4.2), but publishes nothing on the event transport: `k01.events.v1` has only the hand-over of a front conversation. So K21 does not hear of a token that K01 refuses | When K01 builds these steps, its contract gets the event `k01.step.refused` like the other crossings |
| L21-4 | The event about a rights violation in the quality tests (`k15.quality.regression`, K15 LLD 4) names only the run of the tests, so all violations are one incident of the platform. No rule can halt anything for it: K14 takes halts by rule only for agents, tools and action types (K14 LLD 3.2) | `k15.events.v1` names the test set and its area; then K21 opens an incident for each test set, in its area, and a person halts what has to be halted |
| L21-6 | During a halt of the installation, and while the state of K14 is unknown, K03 halts every decision except those about halts (K03 LLD, evaluation). So nobody can read then what has happened | K03 decides about `incident.read` and `incident.manage` then as well |
| L21-7 | Closed incidents, reports and notes, and the people whom they name, have no end of retention | A time that the configuration sets; before the end K21 asks K17 for legal holds |
| L21-8 | After a restore the database has again what was erased since the backup, and nobody tells K21 whose data that was: the entry `k21.erasure` does not name the person | Built in K17 and `libs/go-privacy` (K17 LLD 3.6): K17 names to a holder the erasures that it has confirmed since a time, and the library repeats them. K21 still has to wait for that before it answers |
| L21-9 | K21 opens an incident when K13 halts with the reason `consistency`, and not for `checkpoint_key` (`k13.halted`, K13 LLD 4.1). That reason says that K18 has no record of the last checkpoint and that its key is locked or unknown: the checkpoint can be forged, or K18 can have come back older than it | Open one for both reasons, with the same severity, because this is as serious as a broken chain until somebody knows better. K13 repeats the event every 5 s, so one halt stays one incident |

---

## 7. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| A rule counts from the moment its entry is in the evidence chain (2.1) | The entry is in the chain before the transaction ends. When the database fails in between, the chain names a version that never counted; the next attempt writes another entry with the same version | The other order would let a rule count without its proof (I-03) |
| The entry `k21.erasure` says what an erasure has taken (2.5) | It is in the chain before the transaction ends too. When the database fails in between, nothing was taken yet, and the next attempt writes another entry | As above |
| K05, K09, K10 and K11 tell of the step tokens they refuse (1) | K21 takes their events, but none of the four sends them yet. Until then only the refusals of K02 are signals | The events are newer than those units; steps of agents are not built at K05 and K09 yet |
| A restore replays erasures (K17 HLD 6) | What was erased since the backup is erased again after the start, but K21 answers meanwhile | L21-8 |
