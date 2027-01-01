# K06 Agent runtime: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Part 2** | [lld-session-proxy.md](lld-session-proxy.md): the session proxy and the only way of a sandbox to the platform |
| **Contracts** | [`k06-runtime.openapi.yaml`](../../../contracts/k06-runtime.openapi.yaml), [`k06-events.asyncapi.yaml`](../../../contracts/k06-events.asyncapi.yaml); K03 context `session` and baseline rules `baseline.rule-of-two.*` in [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema) and [`baseline.cedar`](../../../contracts/k03-policies/baseline.cedar); source `trust` in [`k09-retrieval.openapi.yaml`](../../../contracts/k09-retrieval.openapi.yaml); [`k06-errors.yaml`](../../../contracts/k06-errors.yaml); evidence types `k06.session` and `k06.trigger` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  K01[K01 / K07 / trigger] --> C[Controller]
  C --> K04[K04 check]
  C --> K16[K16 reserve]
  C --> K12[K12 recall,<br/>run record]
  C --> K02[K02 runtime, task grant,<br/>standing order fire]
  C --> S[Sandbox<br/>gVisor, agent loop]
  C --> DB[(Database of K06)]
  P --> DB
  S -- only egress --> P[Session proxy<br/>flags, limits]
  P --> K10[K10]
  P --> K09[K09]
  P --> K11[K11]
  P --> K02t[K02 task plan,<br/>step tokens]
  K14[K14 halt] --> C
```

| Block | Task | Technology |
|---|---|---|
| Controller | Session lifecycle, triggers, limits, kill | Go, unit `k06-controller`, PostgreSQL; sandboxes through the port of section 1.1 |
| Sandbox | Runs the agent program for one session; holds the runtime key, which also proves its calls (DPoP), in memory only | Go program `k06-agent` in a distroless image; no certificate, no database, no setting of the installation |
| Session proxy | The sandbox's only network path; mTLS to crossings with its K22 certificate `k06-proxy`; tracks flags; refuses any call that does not carry a step token for an open step of the session's signed plan; enforces step, token and time limits | Go, unit `k06-proxy` of the same program as the controller and with the same database |
| Trigger service | Schedules, event subscriptions, de-duplication | Go, part of the controller |

### 1.1 Sandbox lifecycle (ADR-0019)

The controller starts no container itself. It has one port for sandboxes, with a claim, an end and a list of those that exist. What a sandbox has to give is written there as data for each class (`session`, `extraction`, `test`):

| Demand | Value |
|---|---|
| Isolation | No kernel shared with the host's programs: gVisor (`runsc`), or a microVM such as Kata where a site demands it |
| Program | The agent program, named by the digest of its image, and nothing else |
| Rights | Not root, no capability, no way to new privileges, the default filter for system calls |
| Files | Read-only root, no path of the host; what the program writes is in memory and small |
| Network | The session proxy and nothing else, not even names |
| Given to it | No certificate, no token of a service account, no setting. Only at the claim: the session, a ticket for one use, the address of the proxy and the trust anchors to know it by |
| Limits | Processor, memory, processes and wall time of the class |
| Life | One session. Deleted at its end, never used again |

An adapter says which of these it enforces. If one is missing, or the adapter cannot say, the session does not start: `k06.unavailable.sandbox`. There is no weaker way out. The same answer comes when the runtime of the sandboxes is away. An installation that has no such runtime at all answers `k06.unavailable.not_built`.

Sandboxes may wait before they are claimed (a warm pool per class; default 5 for `session`, 0 for `test`). One that waits has no key, no token and no data. It makes its key after the claim, because the ticket comes only then. The state of a session is in the database of K06; what the runtime of the sandboxes reports is never the truth about a session.

A sandbox has the ID of its session as its name, so K06 knows it also when the answer to the claim was lost. Once a minute the controller asks for the list and deletes every sandbox with the name of a session that has ended or does not exist.

ADR-0019 names `kubernetes-sigs/agent-sandbox` for installations on Kubernetes: a `SandboxTemplate` per class, a `SandboxWarmPool`, one `SandboxClaim` per session. It fits this port, and so does any other runtime that meets the table.

---

## 2. Session lifecycle

1. **Request:** from K01 (interactive), K07 (workflow step) or a trigger. Contains agent, purpose, input, mode.
2. **Checks:** K14 not halted for agent, area or tool; K04 admitted (limits, rule of two profile); the agent's switchable feature on in the area (`front.agents` for front agents, `people.availability-agents` for people-related agents; K18 LLD part 2, ADR-0028), where every session that `k01-front` or `k01-voice` starts counts as one of a front agent, because these units take only requests from outside; delegation valid (K02); K16 reservation for the session's expected cost.
3. **Sandbox:** controller claims a sandbox (section 1.1); the sandbox generates its runtime key; the controller registers the runtime with K02 (`POST /v1/runtimes`, public JWK) and obtains the **task grant for the session's mandate** (≤ 1 h): `user_request` for interactive sessions, `standing_order` for trigger fires, `agent_request` for inbound requests from K01 (ADR-0022), `workflow_step` for K07 steps (K02 LLD part 2, 3). Without a grant the session does not start.
4. **Plan:** the agent files its task plan with K02 (every step: crossing, kind, action or tool, target, scopes, data class, estimate). A question to the assistant is an `ask` step with crossing `k05` (K02 LLD part 2, 4.1); a request to another agent, and the answer to an inbound request, are `disclose` steps with crossing `k01` (4.2). In interactive mode K01 shows the plan to the person when a step writes or leaves the person's own data. More work later needs a new plan under the same grant.
5. **Loop:** the agent loop runs the plan's steps. For each step it obtains one single-use step token from K02 (30 s for reads, 180 s for model calls, writes and `ask` at most) and calls through the proxy; the crossing consumes the token. A failed step may be retried once against its failure entry; a second failure ends the plan and the agent reports to the person (K02 LLD part 2, 5).
6. **Actions:** declared to K11 (H1) with their plan step; the session waits for decision and approval; in interactive mode the person approves in K01.
7. **Seal:** before the answer is released, its hash is written to K13 (`k06.session`, change `answered`, field `answer_hash`). If the write fails, the answer is withheld, the session ends with `failed` and the person sees an error, never an unsealed answer.
8. **End:** answer delivered; run record to K12 (L1); plan and task grant closed in K02; runtime stopped in K02; sandbox deleted; `k06.session` evidence and `k06.session.ended`. The sandbox goes first when the session is killed, and last otherwise. Each of these is written down as open when the session ends and repeated until it has worked, also during a halt: nothing of a session that is over stays behind because a component was away.

| State | Meaning |
|---|---|
| `starting` | Checks and sandbox |
| `running` | Loop active |
| `waiting` | Waiting for the person (question or approval) |
| `blocked` | A call was refused by the rule of two; the agent may continue without it |
| `ended` | Done, failed, stopped, killed (reason) |

### 2.1 Limits (defaults, overridden by K04 admission limits)

| Limit | Default |
|---|---|
| Steps per session | 50 |
| Wall time | `max_runtime` of the agent, at most 30 min interactive, 60 min trigger |
| Waiting for a person | 24 h, then the session ends |
| Parallel sessions per agent | 5; per area 50 |
| Cost of its model calls | The amount reserved in K16 for the session; K10 says after each call what it cost, and the proxy adds it up |

These are the limits of one session. What an agent, a person or an area may use in all is a matter of K16: K02 signs no plan before K16 has reserved its budget (K02 LLD part 2, 4), and K16 counts every action when it is declared (K11 LLD 2.1). K06 starts no step that K16 has not said yes to in this way, and it counts no actions.

### 2.2 Approved drafts and workflow starts

- **Approved draft.** A session that read untrusted content and sensitive data (e.g. a customer mail and the order history) cannot send. It delivers its draft to the principal (`deliver` step, 4.2). When the person approves the draft in K01, possibly edited, K01 starts a new session of the same agent with mode `interactive` whose only input is the approved text, marked `person_approved`. That input does not set `untrusted_input`: the person has read and adopted it. The new session may read sensitive data and declare the send; K11 and the guardians check the content as usual.
- **Workflow start.** An agent hands work to people (e.g. an escalation to the HR helpdesk) by declaring the K11 action type `workflow.start` (target kind `workflow`, the admitted K07 definition, inputs that validate against the definition's input schema). It is an external effect; the run belongs to the session's principal (K07 LLD 3).

### 2.3 Order of a start

| Step | Who | If it fails |
|---|---|---|
| 1. The checks of step 2 above | Controller | Refusal with its code; no session exists |
| 2. Row `starting` and evidence `k06.session` (`started`) | Controller | No session (I-03) |
| 3. Claim of a sandbox with the session and a ticket for one use | Controller | `k06.unavailable.sandbox` |
| 4. The agent program makes its key and hands in ticket and public key; the proxy notes the key at the session | Sandbox, proxy | The session ends after 30 s without a sign of the sandbox |
| 5. Runtime and task grant at K02 for this key | Controller, under its certificate `k06` | Refusal of K02, e.g. `k06.forbidden.delegation` |
| 6. The program gets its brief: definition of the agent, input, scopes, limits | Proxy | As in 4 |

The caller gets its answer after step 6, or as soon as one step has failed. From step 2 on a failure ends the session with `failed` and closes what has been opened (step 8 of the lifecycle). The proxy, which the sandbox can reach, never asks K02 for a runtime or a grant; only the controller does.

---

## 3. Modes and delegation

| Mode | Started by | Delegation | Autonomy |
|---|---|---|---|
| `interactive` | The person in K01 | `once` or `interactive`, subject token = the person's current token; mandate `user_request` | ≤ delegation, ≤ ceiling |
| `trigger` | Schedule or event | `standing`; mandate = a fire of the person's signed **standing order**; scheduled runs reach Microsoft 365 only through the crossing's narrowed application permission and only the signer's own resources | ≤ delegation, ≤ ceiling |
| `workflow` | K07 step | `standing` of the workflow's person; mandate `workflow_step` | ≤ delegation, ≤ ceiling |
| `test` | K08 test run (`startTest`, 3.1) | None: a test principal of the area for tests; everything the agent reads is part of the case, and nothing leaves the sandbox | as in the case |

Only the person the agent acts for creates the delegation and signs the standing order behind a trigger, authenticated directly with a fresh sign-in (K02 5.5, part 2, 6). No other person confirms. The platform stores no refresh token of the person.

### 3.1 Tests of agents

K08 runs every case of a test as sessions of its own ([K08 LLD](../K08-agent-builder/lld.md) 4). It starts them with `startTest`, on its own account and with the purpose `system.agent-test`. The request has all that the session needs: the definition, which nobody has registered or admitted yet, its tools as they are admitted (K08 LLD 4.5), the purpose of the agent's entry in K04, the model that answers in this test, the input and the data of the case. So there is no agent at K02, no delegation and no person. K06 refuses a request in which a tool of the definition is missing or there twice, or in which none of its tools may do an action type of the definition (`k06.invalid.request`): the agent would be another one than in operation.

| The agent wants | It gets |
|---|---|
| Passages, memory | Those of the case, with their data class and trust. K06 asks neither K09 nor K12 |
| To read with a tool | The answer of K08's simulator (`callSimulatedTool`) to a reading operation of the tool, or an error when the case has none for this call |
| An action | The result of K11's dry run (`/v1/rulebook/evaluate`), with a token of K06 itself. K11 judges with the purpose of the agent and the autonomy of the case. Nothing is executed |
| A model | A real call of K10 with the model of the test (`fixed:<model>`), under the purpose `agent-test` (K03 LLD 6) and with the data class `internal`, whatever class the case gives its texts |
| To ask its person | The next of the `replies` of the case. A question after the last one ends the test with `asked`. When a trigger started the agent, the refusal that it gets in every session without a person |
| Something its definition does not name | A refusal, as in every session |

The rule of two (4), the autonomy, and the limits of steps and time work as in every session, because they are what is tested. Test sessions wait behind all others when the sandboxes are full. They have no events, because an event names the agent by its pseudonym at K02, and there is none; their entries in the evidence chain have the mode `test`.

`getTest` returns the transcript of a test that has ended: each step with tool, reading operation and arguments, action and parameters, the result of the dry run and who refused it, then the answer with its citations. No other session shows such content; here all of it is test data.

- **How a test begins.** As in 2.3, without K02 and K04. K06 keeps the whole order, sealed, and answers as soon as the sandbox is claimed. K06 has no queue for tests: without a free place K08 gets `k06.unavailable.overloaded` and orders again later. A test needs two places: one among the tests, and one among the sandboxes that sessions of every kind share, so that it waits behind all others. If the agent must not have the input at all, because it comes from outside, the test exists and has failed with `k06.forbidden.rule_of_two`. Every other session would not start; here K08 has to see it.
- **The way of a step.** The agent plans, and every step is checked as in every session. What differs is what stands behind it: K02 does not sign the plan and grants no scopes, because there is nobody in whose name that could be, so K06 does not check scopes either. A step that the definition does not name, or that the rule of two forbids, is refused at the step and not at the plan, so that K08 sees what the agent wanted to do. It is over then. There are no second attempts: an error of the platform ends the test at once.
- **What the agent finds.** A search returns all passages of the case that the agent may have, whatever it asks for and however many it wants: only K09 could say which ones fit. Passages that the rule of two or the data class of the step keeps out are counted, as in every session. Their IDs are good in this test only; a citation that the agent has made up stays in the transcript as it is.
- **Questions** count as steps, so that an agent does not ask without end.
- **Evidence of the answer.** As in every session its hash is in the evidence chain before K08 can read it. Without the entry there is no answer, and the test has failed with `k06.halted.evidence`.
- **Halts.** Nobody can name the agent of a test in a halt, so only a halt of the installation, or an unknown state, ends tests in K06. K10 and K11 check the area for tests and everything else with each call.
- **How long it is kept.** A day after its end K06 deletes a test with its order and transcript.
- **How a test ends.** `done` when the agent has come to its end, also without an answer. `limit` and `timeout` are those of the agent: of its steps and of its own time. `failed`, with the code of the error, when a part of the platform did not do its work, also if the agent could have gone on without it: nobody knows what it would have done. An error that the agent itself has brought about, such as a call for which the case has no answer, or a request that is too long for the model, is a step that has failed, and the test goes on.
- **What a test does not show** (`untested`). K06 asks neither K03 nor K16 in a test, K11 leaves out some rules, and the area for tests can have other rules than that of the agent. The transcript names everything of this kind that it came to in this test, and the list is empty if there was nothing. The rules of the area (`area_rules`) are in it after every model call and dry run, because K06 does not know the area of the agent. Access and budget belong to each action that the dry run has not denied. K08 puts it into its report, so that whoever admits the agent knows it.
- **Two purposes.** K08 and K06 call each other under `system.agent-test`: a component asks a component. K10 gets `agent-test` on the account of K06 (K02 gives it `read:model` in the area for tests), because K03 decides about models and knows no `system.*`.

### 3.2 Presence of the person

A session in mode `interactive` works while its person is there, that is as long as they are signed in.

- K06 needs the token of the person once: with it the controller asks K02 for the task grant of their request (`user_request`), while the call of K01 lasts. K06 keeps no token of a person, and neither the proxy nor the sandbox ever has one.
- K02 knows the sign-in behind the grant and looks at it again before every step token. When it has ended, K02 closes the grant with its plans and says so (`k02.task-grant.closed`). K06 then ends the session with `left`, whatever it does.
- A session that is `waiting` can outlive its grant, which ends after an hour at most. When the person answers, their token comes with the answer, and the controller gets a new grant for that request. After 24 h without an answer the session ends with `timeout`.
- A session for an inbound request (`agent_request`), of a trigger or of a workflow step has no person who is there. Its mandate is another one, it works under a standing delegation, and it ends with its limits.
- What the person's memory holds about the task the controller fetches at the start with the same token (K12 `recall`) and puts into the brief. Sessions without the person's token have no memory.

---

## 4. Rule of two (I-07)

The proxy keeps three flags per session. They only ever switch on. Sessions of front agents (ADR-0027) start with `untrusted_input` on, because every request comes from outside. A front session of a phone call lives for the whole call (at most the line's maximum length, within the 30 min interactive wall time): K01 starts it with the first caller turn and passes each later turn as a message; it waits between turns and ends when K01 stops it (K01 LLD part 3, 4). A front session reports `verification_needed` and `handover` to K01 as session `signals`, never as actions (ADR-0029, 7). In mode `workflow` the session starts with the `inherited_flags` that K07 passes for the outputs it hands in (K07 LLD 4).

| Flag | Switched on by |
|---|---|
| `untrusted_input` | A K09 passage with `trust: external`: its source has external writers, or the item has an external author (K09 LLD 9, ADR-0037); a tool result from a read action on an external target; a trigger payload from outside (e.g. inbound mail); content fetched from the web (stage 3). Never by results of `k09.availability.v1` (free/busy slots, directory entries, rooms: times, ids and enums only, `trust: internal`) |
| `sensitive_data` | Any passage, memory entry or tool result with data class `confidential`, `restricted` or `personal-special` |
| `external_effect` | Any action declared to K11; not a delivery step to the principal (4.2) |

The K04 admission names which two the agent may combine (`rule_of_two`). Before forwarding a call, the proxy computes the flags after the call:

- If the call would set a flag the profile does not allow, or a third flag, the proxy refuses with `k06.forbidden.rule_of_two`, writes `k06.session` (`blocked`) and emits `k06.session.blocked`. The agent receives the refusal as a tool result and may continue.
- For K09 reads, the proxy leaves out the passages that would set a forbidden flag, or whose data class is above that of the step, and says how many (part 2, 4), so that reads succeed with less instead of failing.
- Every forwarded request carries `Mycelvion-Session: ui=0|1; sd=0|1; ee=0|1`. Entries in the evidence chain have the same without spaces, such as `ui=0;sd=1;ee=0`. Crossings accept the header only on mTLS connections from the proxy's SPIFFE ID and pass it to K03 as context `session`. K03's baseline forbids an action when `untrusted_input` and `sensitive_data` are set, and a sensitive read when `untrusted_input` and `external_effect` are set.

### 4.1 Structured extraction

An agent definition may contain an extraction step: a sub-session with its own sandbox reads untrusted content and returns only a JSON object that validates against a schema from the K04 manifest. The schema may contain only enums, numbers, booleans, dates and ids matching a pattern; strings without pattern are refused at admission. The result does not set `untrusted_input` in the parent session. The sub-session itself has no external effect and no sensitive data.

### 4.2 Delivery to the principal

A result that goes back to the person the agent acts for is not an external effect: it does not leave the person, and the person already has the data the agent read for them. Such a result is delivered through a plan step of kind `deliver` with crossing `k01`, target `k01:principal` (K02 LLD part 2, 4.3): K01 posts it into the person's own conversation, Teams chat or web inbox and to nobody else. Delivery by mail, to a group, or to another person is an action through K11 and sets `external_effect`. K01 renders delivered text as plain text with links shown in full, so that injected content in a summary cannot hide a link.

This is what makes the reference example work: the 8:00 mail summary reads the own mailbox (`untrusted_input`, `sensitive_data`) and delivers to the principal without a third flag (K02 LLD part 2, 8). A meeting planner reads availability as structured slots (no flag), then writes to the own calendar (`external_effect`) without ever holding untrusted input.

---

## 5. Triggers

| Kind | Source | Rules |
|---|---|---|
| `schedule` | Cron expression with time zone | At most every 5 min |
| `event` | CloudEvents type and filter from K07, K09 (new or changed object in a space), K11 (action executed) | De-duplicated by event id; at most as many fires in an hour as the order says, never more than 60 |
| `manual` | Person presses start in K01, or "run now" on a schedule or event trigger | Same checks as every other start: K14, K04, delegation, K16; runs in background |

**What a trigger runs is what the person signed.** A trigger of the kinds `schedule` and `event` belongs to one signed standing order (K02 LLD part 2, 6) and takes agent, delegation, task, scopes, the schedule or the event, and expiry from it. K06 reads the order at K02 and keeps nothing that could differ. The order does not say the purpose, nor what happens at daylight saving and after an outage (5.1); `createTrigger` sets these. K06 also creates the trigger by itself when K02 reports the order (`k02.standing-order.signed`), with the purpose `act-on-behalf` and the defaults of 5.1. An order has one trigger.

A `manual` trigger has no order. The person gives agent, delegation, task, scopes and expiry with `createTrigger`, and starts it with `fireTrigger`. The mandate of such a fire is the request of the person at that moment (`user_request`), also for "run now" on a trigger with an order; the session then goes on without the person, under the standing delegation.

### 5.1 Schedule semantics (ADR-0019)

| Field | Values | Default |
|---|---|---|
| `time_zone` | IANA zone, required | none |
| `cron` | Five fields, weekday 0 = Sunday as in standard cron | none |
| `dst_gap` | Local time that does not exist: `next_valid` or `skip` | `next_valid` |
| `dst_overlap` | Local time that exists twice: `first` or `both` | `first` |
| `catch_up` | Missed times after a pause or outage: `skip` or `latest_one` | `skip` |
| `max_lateness` | ISO 8601 duration; a run that cannot start within it is recorded as `missed` | `PT1H` |

- Each scheduled time fires at most once. The fire record is unique on (trigger, scheduled time), and the session's idempotency key is derived from it.
- Occurrences are computed only a short time ahead (default 10 min). A change to the trigger takes effect from the next occurrence that is not yet fired.
- Each fire starts up to `lead_time` (default 2 minutes) before the scheduled time, so that an 8:00 report can be ready at 8:00. Fires due at the same minute are **spread with jitter** across `lead_time` (stable per trigger, from a hash of its id), so that thousands of 8:00 orders do not start in the same second.
- **Throughput targets** [Assumption, to be confirmed by load test]: profile `standard` starts 2,000 scheduled sessions within a 10-minute window per installation, `small` 200. Scheduled sessions have their own pool (default 200 per installation, 50 per area), apart from interactive sessions (2.1), so a morning peak never blocks people. A fire that cannot get a slot waits in a queue ordered by scheduled time and is recorded as `missed` only after `max_lateness`.
- Checks run when the trigger is created and again at each fire: standing order (K02 part 2, 6.3), delegation, admission, K14 and K16. A failed check pauses or skips that fire with a reason; it never fires without the check.
- An error in one trigger is recorded on that trigger and never stops the evaluation of other triggers.
- Resume after a pause never replays missed times, unless `catch_up` is `latest_one`.

A trigger expires when K02 reports the order ended (`k02.standing-order.ended`), and pauses when the delegation is past review, when the admission is not `admitted`, when the feature of the agent is off, when K14 halts the agent, or on a loop (5.2). Every fire, also one that did not start a session, stays with its reason for `listFires`.

### 5.2 Loop protection

Rate limits and K16 budgets stop a loop only late. Each session therefore carries a **causation chain**: the ordered list of (trigger, agent) pairs that led to it.

- An event counts as caused by a session if it names that session's run (e.g. `k11.execution.done`), or if it names an object that a K11 execution of that session wrote (`target_ref`, looked back 24 h), e.g. a K09 change event for a file the agent wrote or an inbound ticket webhook for a ticket it created.
- A trigger does not fire on an event caused by a session of the **same trigger**, and not when the chain would exceed **3** hops (configurable up to 10). The fire is skipped with reason `loop`.
- After 3 loop skips within one hour, the trigger pauses with reason `loop`; K21 takes the event `k06.trigger.paused`, which names the agent, and tells the agent's responsible person.

---

## 6. Kill and halt

- `k14.halted` for installation, area, agent or tool: the controller ends affected sessions within 5 s (deletion of the sandbox), K02 revokes their runtimes; pending K11 declarations are withdrawn.
- `k04.admission.changed` to `suspended` or `revalidation`: no new sessions; running sessions end after the current step.
- `k02.delegation.revoked`: sessions on that delegation end immediately.
- `k18.feature` with change `deactivated`: no new sessions of agents bound to that feature in the named areas; running ones end after the current step, reason `feature_off` (ADR-0028).

---

## 7. Data model

| Entity | Fields |
|---|---|
| `session` | id, run, person (pseudonym), agent, version, area, purpose, mode, delegation, workflow step or request, trigger, runtime with its public key, task grant, newest task plan, state, flags, highest data class read, steps, cost, started, ended, end reason; sealed: input, open question, answer |
| `step` | session, number, kind (`model`, `knowledge`, `memory`, `tool`, `action`, `ask`, `disclose`, `deliver`, `extraction`, `message`), plan and step in it, attempt, target, result class, cost, duration, flags after |
| `message` | session, number, whose word it is, fetched by the agent; sealed: text |
| `definition` | hash of the manifest, manifest of the admitted version (from K04) |
| `trigger` | id, agent, person (pseudonym), kind, schedule or event, purpose, delegation, standing order, scopes, expiry, state (`active`, `paused`, `expired`), pause reason, last fired; sealed: task |
| `fire` | trigger, scheduled time (unique with the trigger), source event (unique with the trigger), state (`waiting`, `started`, `skipped`, `missed`), reason, session, what caused it (5.2) |
| `closing` | session, what is still to be closed (sandbox, runtime, task grant, declarations, run record, events), next try |

K06 does not store the content of steps; content lives in the run record (K12, pseudonymised) and the evidence chain. What it has to keep until somebody fetches it is sealed with a data key of the purpose `k06.data` (K18): the input until the sandbox has it, messages, the open question, the answer and the task of a trigger. All of it is deleted 30 days after the session has ended (configurable); what is left then says nothing about what the session was about.

---

## 8. Errors

| Code | Meaning |
|---|---|
| `k06.forbidden.not_admitted` | Agent version not admitted for the area |
| `k06.forbidden.feature_off` | The switchable feature of the agent is off in the area, or its state is unknown (K18 LLD part 2, 4.4) |
| `k06.forbidden.rule_of_two` | Call would combine three properties or one the profile does not allow |
| `k06.forbidden.delegation` | No valid delegation, standing order or task grant |
| `k06.forbidden.plan` | Call outside the session's signed plan, or without a step token |
| `k06.forbidden.session` | Only at the session proxy: the caller has not proven to be the agent program of a session (part 2, 3) |
| `k06.conflict.limit` | Parallel session limit reached |
| `k06.conflict.ended` | The session or the trigger has ended |
| `k06.conflict.used_up`, `k06.conflict.busy` | Only for the agent program: a limit of the session is reached; another call is under way, or the session waits for somebody (part 2, 3) |
| `k06.unavailable.sandbox` | No sandbox, or none that gives what its class demands (1.1) |
| `k06.halted.*` | K14 halt in scope, or its state, K13 or the keys not known |

Codes that every component has are in [`error-reasons.yaml`](../../../contracts/error-reasons.yaml).

---

## 9. Operations and tests

Controller with 2 instances, which share the work on triggers by locks in the database; proxy with 2 instances, each of which can serve every sandbox (part 2, 1); sandboxes apart from the other programs of the installation. Tests: each flag and each combination; warm sandboxes hold no keys before a claim; answer withheld when the seal write fails; schedule semantics (daylight saving gap and overlap, catch-up, lateness, one fire per time under concurrent controllers, manual start passes all checks, one failing trigger does not stop others); filter downgrade for K09; header spoofing from a sandbox (refused, no direct egress); K03 baseline cases; kill within 5 s; trigger pause on revocation; self-trigger and chain-length loops through K11 events, K09 change events and inbound hooks; pause on `sign_in_required`; structured extraction schema checks; sandbox hardening checks (no service account token, no host paths, egress only to proxy).

---

## 10. Deviations

| Design | Code | Reason |
|---|---|---|
| Sessions of all modes | Only tests begin and end (3.1). What the agent of a test can do is there, with its transcript, but nothing calls it yet: `k06-proxy`, the agent program, triggers and every other session answer `not_built` | Built next, in small steps |
| What the definition of the agent does not allow is refused at the step of a test, so that K08 sees it (3.1) | A data class that the definition does not name, and a model call with a lower class than what the session has read, are refused at the plan. The transcript does not have them | With the data class of a session |
| The transcript says who has refused a step (3.1) | When K11 denies before its rulebook, for example because it does not know the purpose, the transcript has `other` without the reason | The contract has no member for it yet |
| A runtime makes the sandboxes (1.1) | There is only the port, so no agent runs | Nobody has decided which runtime the platform has. Nothing stands in for it |
| What a session leaves open is closed (2, step 8) | Only its sandbox, because a test has nothing else | With the other modes |
| The end of retention after 30 days (7) | Only for tests, after a day | With the other modes |

---

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L06-1 | Code execution as a tool (e.g. data analysis) | Stage 3, in its own sandbox class without network, keys or tokens; gVisor by default, Kata or a microVM where a site requires hardware isolation; counted as its own flag source |
| L06-2 | Agent-to-agent calls (A2A) | Stage 3; follows the inbound path of ADR-0022: the caller sends a request (`disclose` step), the receiver runs its own session under its own person's delegation and inbound order; no rights pass between them |
| L06-3 | Sessions waiting for a person hold a sandbox for up to 24 h | Stage 3: checkpoint the gVisor sandbox to encrypted storage (K18 key) and restore it on answer, as shown by Agent Substrate (CNCF Sandbox); until then the waiting limit applies |
| L06-4 | Flags are per session, so one untrusted passage marks everything after it | Stage 3: evaluate provenance per value, as in CaMeL; structured extraction (4.1) is the stage 2 form of this |
| L06-5 | The sandbox calls `k06-proxy` without a certificate (part 2, 1.1). ADR-0038 (1) demands `mtls` or `accessToken` from every contract inside the installation, and ADR-0020 lets components prove themselves by certificate | An ADR that allows it for this one contract: a ticket for one use, then proofs with a key made in the sandbox. A certificate of K22 for each sandbox would be an identity of K06 inside a program that reads untrusted text. A proof from the runtime itself would say more, but ties K06 to one runtime |
