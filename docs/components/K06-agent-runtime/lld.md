# K06 Agent runtime: low-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.12 (how K06 knows a front session 2, error for a feature that is off 8; tests of agents 3.1; front sessions of calls and session signals, ADR-0029; feature switches, ADR-0028; front sessions; scheduled throughput and jitter 5.1; delivery to the principal and structured availability under the rule of two; approved drafts and workflow starts, 2.2) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k06-runtime.openapi.yaml`](../../../contracts/k06-runtime.openapi.yaml), [`k06-events.asyncapi.yaml`](../../../contracts/k06-events.asyncapi.yaml); K03 context `session` and baseline rules `baseline.rule-of-two.*` in [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema) and [`baseline.cedar`](../../../contracts/k03-policies/baseline.cedar); source `trust` in [`k09-retrieval.openapi.yaml`](../../../contracts/k09-retrieval.openapi.yaml); evidence type `k06.session` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  K01[K01 / K07 / trigger] --> C[Controller]
  C --> K04[K04 check]
  C --> K16[K16 reserve]
  C --> K02[K02 runtime, task grant,<br/>standing order fire]
  C --> S[Sandbox pod<br/>gVisor, agent loop]
  S -- only egress --> P[Session proxy<br/>flags, limits]
  P --> K10[K10]
  P --> K09[K09]
  P --> K11[K11]
  P --> K12[K12]
  P --> K02t[K02 task plan,<br/>step tokens]
  K14[K14 halt] --> C
```

| Block | Task | Technology |
|---|---|---|
| Controller | Session lifecycle, triggers, limits, kill | Go, PostgreSQL, Kubernetes API; sandboxes through `kubernetes-sigs/agent-sandbox` (section 1.1) |
| Sandbox | Runs the agent loop for one session; holds the runtime key and DPoP key in memory | Go binary in a distroless image, `runsc` RuntimeClass, no service account token, read-only root, seccomp default, non-root |
| Session proxy | The sandbox's only network path; mTLS to crossings with its K22 certificate; tracks flags; refuses any call that does not carry a step token for an open step of the session's signed plan; enforces step, token and time limits | Go, one per node (DaemonSet), state per session in memory and PostgreSQL |
| Trigger service | Schedules, event subscriptions, de-duplication | Go, part of the controller |

### 1.1 Sandbox lifecycle (ADR-0019)

The controller does not create pods itself. It uses the resources of `kubernetes-sigs/agent-sandbox` (Apache-2.0):

| Resource | Use in K06 |
|---|---|
| `SandboxTemplate` | One per sandbox class (`session`, `extraction`, `test`): image digest, `runsc` RuntimeClass (or Kata per site), hardening of section 1, resource limits, network policy that allows only the session proxy |
| `SandboxWarmPool` | Pre-started sandboxes per class and node pool; size per site, default 5 for `session`, 0 for `test` |
| `SandboxClaim` | One per session; binds a warm sandbox to the session id, or starts a new one when the pool is empty |
| `Sandbox` | Deleted at session end; never returned to the pool |

A warm sandbox has no runtime key, no DPoP key, no token and no session data. It receives the session id only when claimed, and generates its keys after that. The controller stores its own session state in PostgreSQL; agent-sandbox state is never the source of truth. If agent-sandbox is unavailable, no session starts and the API answers 503.

---

## 2. Session lifecycle

1. **Request:** from K01 (interactive), K07 (workflow step) or a trigger. Contains agent, purpose, input, mode.
2. **Checks:** K14 not halted for agent, area or tool; K04 admitted (limits, rule of two profile); the agent's switchable feature on in the area (`front.agents` for front agents, `people.availability-agents` for people-related agents; K18 LLD part 2, ADR-0028), where every session that `k01-front` or `k01-voice` starts counts as one of a front agent, because these units take only requests from outside; delegation valid (K02); K16 reservation for the session's expected cost.
3. **Sandbox:** controller claims a sandbox (section 1.1); the sandbox generates its runtime key and DPoP key; the controller registers the runtime with K02 (`POST /v1/runtimes`, public JWK) and obtains the **task grant for the session's mandate** (≤ 1 h): `user_request` for interactive sessions, `standing_order` for trigger fires, `agent_request` for inbound requests from K01 (ADR-0022), `workflow_step` for K07 steps (K02 LLD part 2, 3). Without a grant the session does not start.
4. **Plan:** the agent files its task plan with K02 (every step: crossing, kind, action or tool, target, scopes, data class, estimate). A question to the assistant is an `ask` step with crossing `k05` (K02 LLD part 2, 4.1); a request to another agent, and the answer to an inbound request, are `disclose` steps with crossing `k01` (4.2). In interactive mode K01 shows the plan to the person when a step writes or leaves the person's own data. More work later needs a new plan under the same grant.
5. **Loop:** the agent loop runs the plan's steps. For each step it obtains one single-use step token from K02 (30 s for reads, 180 s for model calls, writes and `ask` at most) and calls through the proxy; the crossing consumes the token. A failed step may be retried once against its failure entry; a second failure ends the plan and the agent reports to the person (K02 LLD part 2, 5).
6. **Actions:** declared to K11 (H1) with their plan step; the session waits for decision and approval; in interactive mode the person approves in K01.
7. **Seal:** before the answer is released, the controller writes its hash to K13 (`k06.session`, change `answered`, field `answer_hash`). If the write fails, the answer is withheld, the session ends with `failed` and the person sees an error, never an unsealed answer.
8. **End:** answer delivered; run record to K12 (L1); K16 commit; plan and task grant closed in K02; runtime stopped in K02; sandbox deleted; `k06.session` evidence and `k06.session.ended`.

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
| Model tokens | from the K16 reservation |


### 2.2 Approved drafts and workflow starts

- **Approved draft.** A session that read untrusted content and sensitive data (e.g. a customer mail and the order history) cannot send. It delivers its draft to the principal (`deliver` step, 4.2). When the person approves the draft in K01, possibly edited, K01 starts a new session of the same agent with mode `interactive` whose only input is the approved text, marked `person_approved`. That input does not set `untrusted_input`: the person has read and adopted it. The new session may read sensitive data and declare the send; K11 and the guardians check the content as usual.
- **Workflow start.** An agent hands work to people (e.g. an escalation to the HR helpdesk) by declaring the K11 action type `workflow.start` (target kind `workflow`, the admitted K07 definition, inputs that validate against the definition's input schema). It is an external effect; the run belongs to the session's principal (K07 LLD 3).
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

K08 runs every case of a test as sessions of its own ([K08 LLD](../K08-agent-builder/lld.md) 4). It starts them with `startTest`, on its own account and with the purpose `system.agent-test`. The request has all that the session needs: the definition, which nobody has registered or admitted yet, the input and the data of the case. So there is no agent at K02, no delegation and no person.

| The agent wants | It gets |
|---|---|
| Passages, memory | Those of the case, with their data class and trust. K06 asks neither K09 nor K12 |
| To read with a tool | The answer of K08's simulator (`callSimulatedTool`), or an error when the case has none for this call |
| An action | The result of K11's dry run (`/v1/rulebook/evaluate`), with the token of the test principal. Nothing is executed |
| A model | A real call of K10 with a model of the definition |
| Something its definition does not name | A refusal, as in every session |

The rule of two (4), the autonomy, and the limits of steps and time work as in every session, because they are what is tested. Test sessions wait behind all others when the sandboxes are full.

`getTest` returns the transcript of a test that has ended: each step with tool and arguments, action and parameters, the result of the dry run and who refused it, then the answer with its citations. No other session shows such content; here all of it is test data.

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
- For K09 reads, the proxy adds the filter that excludes content which would set a forbidden flag (e.g. `trust: internal` only, or data class ≤ `internal`), so that reads succeed with less instead of failing.
- Every forwarded request carries `Mycelvion-Session: ui=0|1; sd=0|1; ee=0|1`. Crossings accept the header only on mTLS connections from the proxy's SPIFFE ID and pass it to K03 as context `session`. K03's baseline forbids an action when `untrusted_input` and `sensitive_data` are set, and a sensitive read when `untrusted_input` and `external_effect` are set.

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
| `event` | CloudEvents type and filter from K07, K09 (new or changed object in a space), K11 (action executed) | De-duplicated by event id; rate limit per trigger (default 60/h) |
| `manual` | Person presses start in K01, or "run now" on a schedule or event trigger | Same checks as every other start: K14, K04, delegation, K16; runs in background |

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

A trigger names agent, purpose, input template, delegation, the signed standing order, the scopes its task needs, and expiry (≤ order expiry). It stops when K02 reports the order ended (`k02.standing-order.ended`), and pauses when the delegation is past review, when the admission is not `admitted`, when K14 halts the agent, or on a loop (5.2).

### 5.2 Loop protection

Rate limits and K16 budgets stop a loop only late. Each session therefore carries a **causation chain**: the ordered list of (trigger, agent) pairs that led to it.

- An event counts as caused by a session if it names that session's run (e.g. `k11.execution.done`), or if it names an object that a K11 execution of that session wrote (`target_ref`, looked back 24 h), e.g. a K09 change event for a file the agent wrote or an inbound ticket webhook for a ticket it created.
- A trigger does not fire on an event caused by a session of the **same trigger**, and not when the chain would exceed **3** hops (configurable up to 10). The fire is skipped with reason `loop`.
- After 3 loop skips within one hour, the trigger pauses with reason `loop`; K21 takes the event `k06.trigger.paused`, which names the agent, and tells the agent's responsible person.

---

## 6. Kill and halt

- `k14.halted` for installation, area, agent or tool: the controller ends affected sessions within 5 s (pod deletion), K02 revokes their runtimes; pending K11 declarations are withdrawn.
- `k04.admission.changed` to `suspended` or `revalidation`: no new sessions; running sessions end after the current step.
- `k02.delegation.revoked`: sessions on that delegation end immediately.
- `k18.feature` with change `deactivated`: no new sessions of agents bound to that feature in the named areas; running ones end after the current step, reason `feature_off` (ADR-0028).

---

## 7. Data model

| Entity | Fields |
|---|---|
| `session` | id, run, agent, version, area, purpose, mode, delegation, task grant, task plans, trigger, state, flags, steps, started, ended, end reason, reservation |
| `step` | session, number, kind (`model`, `knowledge`, `memory`, `action`, `extraction`, `message`), target, result class, tokens, duration, flags after |
| `trigger` | id, agent, person (pseudonym), kind, spec, purpose, input template, delegation, standing order, scopes, state (`active`, `paused`, `expired`), last fired |

Step content is not stored by K06; content lives in the run record (K12, pseudonymised) and the evidence chain.

---

## 8. Errors

| Code | Meaning |
|---|---|
| `k06.forbidden.not_admitted` | Agent version not admitted for the area |
| `k06.forbidden.feature_off` | The switchable feature of the agent is off in the area, or its state is unknown (K18 LLD part 2, 4.4) |
| `k06.forbidden.rule_of_two` | Call would combine three properties or one the profile does not allow |
| `k06.forbidden.delegation` | No valid delegation, standing order or task grant |
| `k06.forbidden.plan` | Call outside the session's signed plan, or without a step token |
| `k06.conflict.limit` | Parallel session limit reached |
| `k06.halted` | K14 halt in scope |

---

## 9. Operations and tests

Controller with 2 instances (leader election for triggers), proxy as DaemonSet, sandboxes on a dedicated node pool with `runsc`. Tests: each flag and each combination; warm sandboxes hold no keys before a claim; answer withheld when the seal write fails; schedule semantics (daylight saving gap and overlap, catch-up, lateness, one fire per time under concurrent controllers, manual start passes all checks, one failing trigger does not stop others); filter downgrade for K09; header spoofing from a sandbox (refused, no direct egress); K03 baseline cases; kill within 5 s; trigger pause on revocation; self-trigger and chain-length loops through K11 events, K09 change events and inbound hooks; pause on `sign_in_required`; structured extraction schema checks; sandbox hardening checks (no service account token, no host paths, egress only to proxy).

---

## 10. Open points

| No. | Point | Proposal |
|---|---|---|
| L06-1 | Code execution as a tool (e.g. data analysis) | Stage 3, in its own sandbox class without network, keys or tokens; gVisor by default, Kata or a microVM where a site requires hardware isolation; counted as its own flag source |
| L06-2 | Agent-to-agent calls (A2A) | Stage 3; follows the inbound path of ADR-0022: the caller sends a request (`disclose` step), the receiver runs its own session under its own person's delegation and inbound order; no rights pass between them |
| L06-3 | Sessions waiting for a person hold a sandbox for up to 24 h | Stage 3: checkpoint the gVisor sandbox to encrypted storage (K18 key) and restore it on answer, as shown by Agent Substrate (CNCF Sandbox); until then the waiting limit applies |
| L06-4 | Flags are per session, so one untrusted passage marks everything after it | Stage 3: evaluate provenance per value, as in CaMeL; structured extraction (4.1) is the stage 2 form of this |
