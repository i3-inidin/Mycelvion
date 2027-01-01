# K02 Identity: low-level design, part 2: mandates, task plans and standing orders

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md) · **Part 3** [lld-service-accounts.md](lld-service-accounts.md) (mandates under a service account) · **Part 5** [lld-agents.md](lld-agents.md) (delegations, runtimes, checks at every exchange) |
| **Decisions** | [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0018](../../decisions/ADR-0018.md) (post-quantum) |
| **Contracts** | [`k02-identity.plans.yaml`](../../../contracts/k02-identity.plans.yaml), [`k02-identity.plans.schemas.yaml`](../../../contracts/k02-identity.plans.schemas.yaml), claim `stp` in [`k02-access-token.schema.yaml`](../../../contracts/k02-access-token.schema.yaml); evidence types `t.*`, `k02.task-grant`, `k02.standing-order`, `k02.order-key` |

---

## 1. Principle

**Agents hold approvals, never permissions** (I-22). Administrators set what may be done at all, in the customer's IDM and target systems and in Mycelvion's policies. The crossings hold the credentials and use them only for an approved step. An agent brings, in this order:

| Approval | Says | Where |
|---|---|---|
| Delegation | The person allows this agent to obtain short-lived rights within these scopes | [Part 5](lld-agents.md), 2 |
| Mandate | There is a reason to act now: the person's request, a fire of the person's signed standing order, an inbound request covered by the person's inbound order (6.5), or a workflow step | 3 |
| Task grant | The right for exactly this mandate, bound to one run and one runtime | 3 |
| Task plan | Every step the task will take, checked and signed | 4 |
| Step token | One step, one target, single use, seconds to minutes | 4 |

Without a mandate no right can be obtained, even under a valid delegation. When the task ends, its grant, plan and tokens end with it.

Every scope names an **access mode** (ADR-0022): `read`, `write` (create or send), `change`, `delete`, `disclose` (give information to someone other than the person), e.g. `read:calendar/self`, `disclose:calendar/free-busy`; resources come from the closed pattern list of K03 LLD 3.2. Modes are independent and only shrink from delegation to grant to step.

## 2. Data model

| Table | Main fields | Notes |
|---|---|---|
| `task_grant` | id, delegation, principal, instructor (service accounts), mandate_kind `user_request / standing_order / agent_request / workflow_step`, mandate_ref, scheduled (for orders) or step (workflows), purpose, runtime, run, signed_in (of the person behind a request), scopes[], expires ≤ 1 h, state `open / closed / expired`, closed_at, closed_reason | Unique on (mandate_kind, mandate_ref, scheduled or step): one grant per mandate |
| `task_plan` | id, grant, purpose, summary, deadline ≤ grant expiry, plan_hash (RFC 8785 canonical JSON), signature (JWS, K18 `k02.task-plan`), state `signed / closed / failed / expired`, decisions (K03, K04, K16, K11 per step) | Immutable after signing, except `state` |
| `plan_step` | plan, number, crossing `k01 / k05 / k09 / k10 / k11`, kind `read / model_call / write / ask / disclose / deliver` (`ask` only with `k05`, 4.1; `disclose` and `deliver` only with `k01`, 4.2 and 4.3), action, target, scopes[], data_class, estimate_s, state `pending / token_issued / done / failed / unresolved / blocked / unknown`, attempts ≤ 2 | |
| `step_token_issued` | plan, step, attempt, jti, expires | Unique on (plan, step, attempt): one token per attempt |
| `standing_order` | id, signer, delegation, agent, content (canonical JSON), content_hash, signature_set, state `active / expired / revoked / ended`, ended_reason, last_fired | Content per contract `StandingOrderContent` |
| `order_key` | id, holder, passkey_credential_id, passkey_public_key, k18_key_ref (ring `k02.order/<pseudonym>`), certificate (optional, K22), state, created, revoked_at | One active key per person |

The crossings keep their own replicated store of consumed `jti` values, kept until the token's expiry plus skew; K02 does not consume step tokens.

## 3. Mandates and task grants

1. **Who asks.** For a user request: K05 or the K06 controller, with the person's current access token and in the run of the request. For a standing order fire or an inbound request: the K06 controller. For a workflow step: K07, which names the person the run belongs to. These have no token of a person; they come with their K22 certificate and the purpose `system.agent-sessions`. Agents never create grants.
2. **Checks.** The mandate exists and belongs to this delegation and its person; a standing order is active and its fire is due (from `lead_time`, default 2 minutes, before the scheduled time until `max_lateness`, 6.3); a workflow step is the current step of its run. The runtime runs an agent of this delegation, and the caller may use it (part 5, 3); a personal instance works only for its person. The delegation passes checks 5 and 6 of part 5, 3.
3. **Scope.** The caller asks for what the mandate declares: the trigger's or workflow step's scopes, or for a request what K05 or the K06 planner derived from it. The delegation, the agent and its admission in K04 must cover every one of them. If one is not covered, the whole request is refused. K02 leaves nothing out silently, because a task that starts with less than it needs fails later, and nobody can say why.
4. **Service accounts.** For an organisational agent the grant is issued under its service account; the instructing person (user list member, or owner or deputy for standing orders) is recorded in the grant and carried as `ins` in every step token ([part 3](lld-service-accounts.md), 4).
5. **Binding and end.** The grant names its run, its runtime and the **purpose** the agent works for (K03 catalogue), which all its plans have as well. It lasts at most 1 hour, never longer than its runtime or its delegation. The K06 controller closes it when the session ends, K07 when the step completes (`DELETE /v1/task-grants/{grant}`). K02 closes it at expiry, when the person's session is over (part 5, 3), and with its delegation or its runtime. Whoever ends it, its plans and tokens end too, and `k02.task-grant.closed` says why. A closed grant is never reopened; another run needs another mandate. A delegation of mode `once` closes with its single grant.

## 4. Task plans and step tokens

**Filing.** The agent runtime files its plan for its open grant (`POST /v1/task-plans`): purpose, summary, deadline and each step with crossing, kind, action (action type, tool id with version, retrieval operation or model use), target, scopes, data class and estimated duration. It does so over the session proxy of K06, with a DPoP proof of its key. It has no token yet, because every token of an agent belongs to a step of a signed plan. An agent that learns on the way what comes next files a further plan under the same grant; each one is checked and signed by itself.

**Checks per step** (any failure refuses the whole plan; the reason is in K13 only):

1. Step scopes ⊆ grant scopes; crossing and target allowed for the scope; scope modes match the step's kind (`read` for read, model_call and ask; `write`, `change` or `delete` for write; `disclose` for disclose).
2. K03 decision for principal, agent, purpose, data class and target (`k03.decision.v1`, batch), for every step whose resource K02 can name itself: what a scope says about mailboxes, calendars, files and other targets. For documents, spaces and models the crossing asks when the step comes, because only it knows what the step touches. A plan is no permission: K03 decides again at every step.
3. Tool, model route or source admitted for this agent in K04.
4. K16 reserves the estimated budget for the plan.
5. Write steps: K11 rulebook dry run (`/v1/rulebook/evaluate`): `deny` refuses the plan, `refer` passes, because a person decides at the step; the full check runs again at H2.
6. Estimate within the cap of its kind (reads and disclose 30 s; model calls, writes and ask 180 s; installations may set lower caps).

**Signing.** K02 computes the RFC 8785 canonical form, has K18 sign it with purpose `k02.task-plan` (ML-DSA-65), writes `t.plan` with `change: signed` and returns the plan. A signed plan never changes. A step outside it is refused; more work needs a new plan under the same grant.

**Step tokens.** For each step the agent exchanges at `/v1/token` with `plan_step`. K02 runs checks 1 to 10 of part 5, 3, issues one access token with audience = the step's crossing, scope = the step's scopes, claim `stp` and lifetime = the estimate (capped), and records it in `step_token_issued`. Writes also get a K19 action token at H3, which names the same step.

**Consumption.** The crossing verifies the token (part 1, 4.3), consumes its `jti` atomically in its replicated store, checks that the request matches the step's action and target, does the work with its own credential, and writes `t.step` with result and actual duration. A second presentation of the same `jti` is refused (`step_mismatch` or `token_consumed`), and the crossing tells it in the event `<crossing>.step.refused`, which is an incident about the agent (K21 LLD 1). A derived token (4.1) leads to no such event, because the agent has never had it.

**End.** The K06 controller, which sees every result, closes the plan when the task ends (`DELETE /v1/task-plans/{plan}`), with the outcome `failed` after a second failure of a step (5). The person the agent works for can close it at any time. K02 closes it with its grant and at its deadline. Closing revokes outstanding step tokens through the revocation list and publishes `k02.task-plan.closed`.

### 4.1 Assistant steps

An agent asks the assistant (K05) for a grounded answer through a step of its own: crossing `k05`, kind `ask`, action `k05.ask`, target `k05:conversation/new` or `k05:conversation/<id>` of a conversation the same run started, scope `read:knowledge` or narrower, cap 180 s. K05 holds no credential (I-22): it consumes the step token like a crossing and reaches K09 and K10 only through **derived step tokens**.

- **Derivation.** For each of its calls to K09 or K10 under the step, K05 exchanges at `/v1/token` with `subject_token` = the step token it consumed and `plan_step`. K02 accepts this only from K05 (by its K22 certificate, which also says who the new outer actor is), only for a step with crossing `k05` whose token K05 has consumed, and issues a token with audience `k09` or `k10`, K05 as outer `act` over the agent, scope ⊆ the step's scopes, the same `stp` plus `drv` (1 to 16), and a lifetime ending at the step's own cap.
- **Limits.** At most 16 derived tokens per attempt (an answer usually needs 4 to 6: planner, retrieval, composer, verifier). The budget K16 reserved for the plan at filing includes the step and covers K05's model calls; K10 charges them to that reservation.
- **Consumption.** K09 and K10 consume each derived token once, check that the outer actor is K05 and the step's crossing is `k05`, and evidence the call as usual (`f.retrieval.evidence`, `f.model`). Only K05 writes `t.step` for the step, with the answer's outcome. An abstention is `done`; `unavailable` is `failed` and can be retried once.
- **Channels.** Agents call K05's API directly through the session proxy (`k05.assistant.v1`, `askNew` or `ask`). The MCP and REST tools `ask`, `search` and `cite` of K01 serve people's own clients and refuse tokens with an agent in the actor chain. External agents ask through an inbound request (6.5).

### 4.2 Disclosure steps

Information leaves the person only through a step of kind `disclose` with crossing `k01` (ADR-0022): when an agent answers an inbound request, and when an agent sends a request to another agent (the request text discloses the person's data too). Scope `disclose:<resource>`, target `k01:request/<id>` or `k01:agent/<agent>`, cap 30 s. K01 consumes the token, checks that the released content's data classes and sources are covered by the step's `disclose` scopes (from the evidence of the run: K09 sources, K05 claims, connector reads), releases it to that target only, and writes `t.step` and `t.request` with what was disclosed. Uncovered parts are withheld, never summarised.

**About the requester only.** A scope `disclose:<kind>/requester` (ADR-0023) covers only items whose subject is the requester: the person who sent the request, or the account an external requester is bound to (ADR-0027). The subject comes from the read's evidence (K09 `row_owner` hit, connector record owner), never from the agent's text. K01 withholds every item with another subject or none.

### 4.3 Delivery steps

A result for the principal goes back through a step of kind `deliver` with crossing `k01`, target `k01:principal`, cap 30 s, scope `read:<resource>` of what it summarises. K01 consumes the token, posts the content to the principal of the plan only (own conversation, Teams chat or web inbox, as the mandate names), and writes `t.step`. A deliver step is not an external effect under the rule of two (K06 LLD 4.2); a mail to the person is a `mail.send` through K11 and is one.

### 4.4 Tokens for the components that decide about a step

A crossing that works on a step has to ask others about it: K03 decides, K16 reserves, K19 issues the action token, K13 proves, K18 signs. They answer for a person, an agent and a step, and take all three only from a token made out to them (I-16). So the rule that an agent's token is consumed and never exchanged (part 1, 5.4) has a second exception besides 4.1:

- **Who:** the component the token is made out to, by its K22 certificate: a crossing (K01, K05, K09, K10 or K11) with the step token, and after them K03, K16 or K19 with the token they were called with (e.g. K19 for K03).
- **For whom:** only `k03`, `k13`, `k16`, `k18` and `k19`. They decide, prove and sign; none of them reads a source, calls a model or acts. Every other audience stays refused, so no further work comes out of a step. K18 decides by certificate about every key but those of a person (K18 LLD 4.3), and its rules say which component may use them.
- **What comes out:** the same `sub`, `act`, `ins`, `req`, `area`, `del`, `stp`, `aut` and `scope`, with `client_id` and `cnf` of the component that asked. It ends with the token it comes from at the latest, and so with the step.
- **What it is not:** a new attempt. K02 does not count it, and the receiver does not consume it: a decision can be asked for twice, an entry can be repeated. The step still happens once, because its crossing consumes the step token once. K02 does not demand that this has happened already: K11 needs the decisions at the declaration and consumes the token at the execution (K11 LLD 3 and 4).

K02 refuses these exchanges until it issues step tokens.

## 5. Failure and retry

- A step whose token expired before use, whose target answered with an error, or that timed out is `failed` (entry `t.step` by the crossing).
- The agent may obtain **one** replacement token for that step (attempt 2), citing the failure entry in `retry_of` as `<sequence>@<hash>` (ADR-0038). K02 checks that the entry is a `t.step` of this plan, step and attempt 1 with result `failed`, or with result `unresolved` and `idempotent: true` (ADR-0034).
- Any other write whose outcome is `unresolved` is first resolved by K11 according to the tool's outcome guarantee: by the observer, or by a person for tools that prove nothing (K11 LLD 2.4, 4). Until then K02 and K19 refuse the retry, so no action is executed twice. A write resolved as `unknown`, or blocked by a guardian (`t.step` result `blocked`, ADR-0038), is never retried; it closes the plan like a second failure.
- A second failure of the same step closes the plan with state `failed`. The agent reports to the person what was done and what failed; a new attempt needs a new mandate (for a request: the person asks again).

## 6. Standing orders

### 6.1 Signing

The person opens the order view in K01 and signs in afresh (at most 5 minutes, MFA where reported). K01 shows the order content: agent, task in the person's words, scopes, own resources, schedule with time zone, expiry (at most 90 days) and delivery channel. The passkey signs the SHA-256 of the canonical content as WebAuthn challenge. K02 verifies the assertion, checks that every resource is the signer's own (own mailbox, own files, own calendar) or a source whose rights K09 holds, and has K18 add the ML-DSA-65 signature with the person's key in ring `k02.order/<pseudonym>`; K18 signs only on a request that carries the person's fresh access token (I-13 style: no administrator can sign for the person). The order is valid only with both signatures.

### 6.2 Firing

The K06 controller fires the order's trigger and asks for a grant with mandate `standing_order` (order, scheduled time). The agent then files its plan as usual. Scheduled runs reach Microsoft 365 only through the crossing's narrowed application permission (part 1, 5.6).

### 6.3 Checks at every fire

Before a grant is issued: signer `active`, order key not revoked, order `active` and not expired, delegation valid, agent admitted, fire within `lead_time` before and `max_lateness` after the scheduled time, and for class B IDMs the 7-day fresh sign-in review not missed. Any failure refuses the fire (`k02.standing-order` with `change: refused`).

### 6.4 End

An order ends when the signer revokes it, at expiry, when the order key is revoked, on deprovisioning, suspension or erasure of the signer (K17 destroys the ring with certificate), when the delegation ends or the agent is withdrawn, and through K14. It is never transferred to another person. K02 publishes `k02.standing-order.ended`; K06 stops the trigger and informs the agent's responsible person without personal details beyond what K21 allows.

### 6.5 Inbound standing orders (ADR-0022)

A standing order may carry an `inbound` rule instead of a schedule: requesters (people, groups, agents, registered partners (ADR-0027)), scopes including the `disclose` scopes for the answer, own resources and a daily limit. Signing, checks and end are those of 6.1, 6.3 and 6.4.

1. K01 receives a request for the agent, records `t.request` (`received`) and asks K02 for a matching active inbound order of the agent's person.
2. **Covered:** K06 starts a session with mandate `agent_request` (request, order). The agent files a plan within the order's scopes (reads, ask steps, one `disclose` step to the request), and K02 checks it as any plan. The requester's own rights play no part; no delegation passes from agent to agent (I-06).
3. **Not covered:** the request waits in the person's inbox in K01. If the person accepts it, it runs as the person's own request (`user_request`) with their live session; if they decline or it expires, the requester gets `declined` or `expired`.
4. The requester only learns the state and the released answer, never the reason for a refusal.

### 6.6 Orders that an event starts

A standing order may carry an `event` rule instead of a schedule: the type of an event of K07, K09 or K11, the values its data must have, and how many events count in an hour. The person signs all of it. K06 fires the order's trigger for such an event (K06 LLD 5) and asks for the grant with mandate `standing_order` (order, time of the event). Signing, checks and end are those of 6.1, 6.3 and 6.4; the time of the event takes the place of the scheduled time.

## 7. Order keys

| Aspect | Design |
|---|---|
| Form | Dual signature (guideline 7.3): a passkey on the person's device (classical, device-bound) and an ML-DSA-65 key in K18 ring `k02.order/<pseudonym>` (user-bound, like `k12.user`) |
| Enrolment | At the first standing order, after a fresh sign-in (`POST /v1/order-keys`); optionally a K22 certificate binds both public keys to the IDM's immutable subject |
| Protection | The passkey never leaves the device; the K18 key never leaves the key store and is used only with the person's fresh sign-in |
| Revocation | By the person in K01, on deprovisioning, suspension or erasure, or by K14 on suspected compromise; every order it signed ends from the cut-off time |

## 8. Example: the 8:00 mail summary

1. The person signs in afresh, creates a standing delegation `read:mailbox/self` for the summary agent, and signs a standing order "daily 08:00 Europe/Tallinn, own mailbox, summary to my Teams chat, 90 days".
2. At 07:58 the K06 controller fires the trigger and gets a grant for (order, 08:00). K02 runs the checks of 6.3.
3. The agent files a plan: step 1 read the own mailbox through K09 (estimate 20 s), step 2 summarise through K10 (90 s), step 3 deliver to the principal through K01 (kind `deliver`, 30 s; 4.3). K02 checks and signs it.
4. For each step the agent gets one step token; K09 reads only the signer's mailbox through the narrowed application permission; K10 summarises; K01 posts the summary into the person's Teams chat. The session holds `untrusted_input` and `sensitive_data` but never `external_effect`, so the rule of two is kept (K06 LLD 4.2).
5. The summary is delivered; the session ends; grant and plan close. At 09:00 the agent has no way to read the mailbox, because no mandate exists.
6. If the person leaves the organisation, deprovisioning (class A) or the missed review (class B) ends the order, and the next fire is refused.

## 9. Failure cases

| Failure | Behaviour |
|---|---|
| K18 unavailable at plan signing | Plan refused `503 k02.halted.keys`; nothing runs unsigned |
| K03, K04, K16 or K11 unavailable during plan checks | Plan refused as halted (`retryable: true`); never allowed by default |
| Crossing's consumed-`jti` store unavailable | The crossing refuses step tokens (halt), it never accepts them unchecked |
| Fire too late (beyond `max_lateness`) | Recorded as missed by K06; no grant |
| Order key or passkey lost | The person revokes it in K01 and enrols a new key; existing orders must be signed again |

## 10. Tests

| Level | Content |
|---|---|
| Unit | Canonical plan hash, step caps per kind, scope mode per step kind, derived token count per assistant step, retry rules, lead time and lateness window, own-resource check |
| Contract | `k02-identity.plans.yaml` against the implementation; `stp` claim schema |
| Integration | 8:00 example end to end with K06, K09, K10, K11 and K13; interactive plan with session-bound OBO; RBAC for Applications scope in the Entra test tenant |
| Negative | Plan with a step outside the grant; changed plan after signing; second token for one attempt; retry without failure entry; retry of an unresolved write; third attempt; order for another person's mailbox; derivation requested by a component other than K05, for a step that is not `k05`, before K05 consumed the step token, or a 17th time; agent token presented at K01 MCP; `read:calendar` without `disclose:calendar` answering an inbound request; disclosure to a target other than the requester; inbound request outside the order's requesters or over its daily limit; order with one signature only; fire after key revocation; fire for a deprovisioned signer |

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L02-8 | Estimates that are systematically too low | K15 compares estimate and actual duration per agent and tool; K21 reports outliers; caps stay fixed |
| L02-9 | Plans with many small read steps | Allow a read step to cover a bounded set of resources (frame as in K19) instead of one step per item; decide with the K06 LLD |
| L02-11 | K02 cannot see how a step ended: K13 shows an entry only to its writer or for the token of a person, and `retry_of` names a `t.step` of a crossing | K13 lets K02 (and K19, which refuses the retry of an action) read entries of type `t.step` by their number, with their certificate |
| L02-12 | K16 takes reservations from K06 and K10 only, so K02 cannot reserve for a plan (4, check 4) | K06 reserves for the session before it asks for the grant, and K02 checks nothing about money; K16 decides again at every call anyway |
| L02-24 | After a restore the delegations of somebody who was erased since the backup are `active` again until K17 has said whom to erase again, and K02 is ready without K17 ([part 1](lld.md), 3.7) | After its start K02 gives no task grant and no token from a delegation before K17 has answered once. To be built with the task grants |

---

## 12. Deviations

**Nothing of this part is built.** Every operation of the contract answers `501 k02.unavailable.not_built`: task grants, task plans, standing orders and order keys. `token` refuses `plan_step` and `retry_of`, so no agent gets a token. Of what comes before them, only delegations exist ([part 5](lld-agents.md), 5).

When plans are built, they will at first differ from the design in these points:

| Difference to the design | Why | Until |
|---|---|---|
| No budget will be reserved when a plan is filed | L02-12 | It is decided |
| The state of a step will end at `token_issued`; what came of the step is in its entry `t.step`. A second attempt will be refused | L02-11 | K13 lets K02 read these entries |
| The mandates `standing_order` and `agent_request` will still answer `not_built` | They need order keys | Standing orders are built |
