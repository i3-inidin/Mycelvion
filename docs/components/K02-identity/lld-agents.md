# K02 Identity: low-level design, part 5: agents and what people let them do

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-task-plans.md](lld-task-plans.md) · **Part 3** [lld-service-accounts.md](lld-service-accounts.md) |
| **Contracts** | [`k02-identity.agents.yaml`](../../../contracts/k02-identity.agents.yaml) with [`k02-identity.agents.schemas.yaml`](../../../contracts/k02-identity.agents.schemas.yaml), [`k02-identity.delegations.yaml`](../../../contracts/k02-identity.delegations.yaml), `agent_rules` in [`k02-configuration.schema.yaml`](../../../contracts/k02-configuration.schema.yaml); evidence `k02.agent`, `k02.deployment`, `k02.delegation`, `k02.runtime`; events `k02.agent.changed`, `k02.deployment.changed`, `k02.delegation.*`, `k02.runtime.*` |
| **Decisions** | [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0022](../../decisions/ADR-0022.md) (access modes) |

---

## 1. Owner or responsible person leaves

An agent must never depend on one person's employment to stop safely, nor run on without anyone answerable for it.

1. When the owner or the responsible person of an agent becomes `suspended`, `deprovisioned` or `erased`, or leaves the agent's area, K02 sets `orphaned_since` on the definition, in the transaction of that change (evidence `k02.agent`, change `orphaned`). K21 hears of it (finding `agent_orphaned`, with the end of the grace period) and turns to the administrators of the area and to the other of the two.
2. **Grace period** per area (default 7 days, at most 30): the agent keeps working while the other of the two is active. If both are inactive, or the period ends without a reassignment, check 4 of section 3 fails and the agent stops; K21 hears of that too (`agent_grace_ended`). The agent stays `active` and keeps its delegations, so it goes on as soon as somebody has taken over, or both are active again (change `restored`, finding `agent_reassigned`).
3. **Reassignment:** an area administrator proposes a new owner, a new responsible person or both (`POST /v1/agents/{agent}/reassignments`, with a reason); a second one confirms within 7 days (four eyes, never the proposer, never with an agent token). The new person must be active in the agent's area, also at the confirmation. Evidence `reassignment_proposed` and `reassigned`, `reassignment_rejected` or `reassignment_expired`. While the owner is active, they can hand the agent over themselves with `PATCH /v1/agents/{agent}`.
4. Personal instances (K01 LLD 2.7) end with their person; they are never reassigned.
5. Service accounts follow the same rules for owner and deputy, without grace period when both are gone ([part 3](lld-service-accounts.md), 3).

---

## 2. Delegations

**Create.** Only the person who delegates, for themselves and to the agent that acts for them, over K01 and never with the token of an agent. They have signed in at the IDM at most 5 minutes ago. Otherwise the answer is `403 k02.forbidden.sign_in_too_old`, and K01 sends them there again. K02 keeps the hash of that sign-in's assertion with the session; the delegation and its K13 entry have it from there. K02 checks:

- The agent is `active` in the area of the token. If it has a service account, only the owner of this account delegates ([part 3](lld-service-accounts.md), 4).
- Every scope is covered by one that the agent is allowed. A scope covers itself, and one for the knowledge of the area covers the same mode for each of its spaces: `read:knowledge` covers `read:space/<id>`. K02 knows nothing else about what a resource contains.
- The autonomy is at most the agent's ceiling and that of the area.
- There is a reason: a short code, which is in the evidence, and words if the person likes, which only they see and which their erasure removes. In the database the words are sealed; the answer to the creation leaves them out, because it is kept for a repeat of the request.

An agent that is not `active` does not exist for anybody but those who answer for it (4). A scope that is not covered, more autonomy or a longer time than allowed, or a beginning (`valid_from`) that is over by more than 30 s is `400 k02.invalid.delegation`; the detail names the rule.

The person's own confirmation is sufficient; no second person is involved. Other kinds of delegation (on behalf of someone else, by an administrator, agent to agent) do not exist.

| Mode | The agent works | Ends |
|---|---|---|
| `once` | For one request, while the person is signed in | With its one task grant, at the latest at `expires` |
| `interactive` | For every request of the person, while they are signed in | At `expires` |
| `standing` | Also when nobody is there: for standing orders and steps of a workflow | At `expires`, and earlier without a review |

A delegation ends after 90 days at the latest; an area can allow less (4).

| State | Meaning |
|---|---|
| `pending` | It begins later (`valid_from`) |
| `active` | The only state in which it permits anything |
| `review_overdue` | Nobody has confirmed it in time; it works again as soon as the person does |
| `expired`, `closed` | Its time is over; the one grant of a `once` delegation has ended |
| `revoked` | Somebody has ended it, or K02 has |

**Review.** At `review_due` the person confirms a standing delegation, again with a fresh sign-in: every 30 days, or every 7 days if the IDM does not tell K02 who has left (class B, [part 6](lld-provisioning.md), 6.3). Without the confirmation it stops working; it is never extended silently. All delegations of a person that are due within the next 7 days are reviewed together in one fresh sign-in (`POST /api/v1/me/delegations/reviews`); each is confirmed or ended individually and evidenced on its own.

**Revoke.** The person who has given it, the owner or the responsible person of the agent, an administrator of the area, or K02: when the person is deprovisioned or erased (K17), leaves the area (`area_change`), or the agent is retired. No new token exists from then on, its grants and plans end, and what is on its way ends over the revocation list (part 6, 6.4). Whoever wants to end it says in which role; without this role the answer is a refusal, and without the right to see the delegation it does not exist. What a person ends is proven before it takes effect; it does not need the key of their words, so it goes on while K14 has halted `k02.data`. What K02 ends takes effect together with its cause, for all delegations at once, and each has an entry of its own afterwards. While a person is only suspended, their delegations stay: K03 allows nothing in their name.

---

## 3. An agent at work

```mermaid
sequenceDiagram
  participant R as Agent runtime
  participant K06 as K06 controller, session proxy
  participant K02 as K02 token service
  participant K04 as K04 registry
  participant K13 as K13
  participant K18 as K18
  R->>R: generate key pair (ML-DSA-65) in memory
  K06->>K02: POST /v1/runtimes (deployment, public JWK), certificate of K06
  K02->>K04: is this version admitted, and within which limits?
  K02->>K02: agent active, somebody answers for it, reviews not overdue
  K02->>K13: k02.runtime (started)
  K02-->>K06: runtime, version to run, expires
  K06->>K02: task grant for a mandate (part 2, 3)
  R->>K02: over the proxy: POST /v1/task-plans, proof of the runtime's key (part 2, 4)
  R->>K02: over the proxy: /v1/token, subject_token = delegation, plan_step, proof of the runtime's key
  K02->>K02: checks 1-10 (below)
  K02->>K18: sign
  K02->>K13: k02.token.exchange
  K02-->>R: step token (single use, ≤ 30 s or 180 s, aud, scope, del, stp, cnf)
```

**A runtime proves itself with its key.** The sandbox makes a key pair, and only the public half leaves it. The controller of K06 registers this half with its own certificate; K07 does the same for steps of a workflow that it carries out itself. From then on a DPoP proof (RFC 9449) with the key says who files a plan or asks for a token, for this address and this minute only. A second signed statement beside it, an `actor_token`, would say nothing more, so K02 refuses it from a runtime. The step token is bound to the same key. No key ever belongs to two runtimes. Only the component that has registered a runtime stops it, and grants for it go to this component, or to K05 for the request of a person.

**Whether the person is still there** K02 finds out itself; nobody passes the token of a person around. For the request of a person, `createTaskGrant` comes once with their token, and K02 keeps the time of the sign-in behind it with the grant. Under a delegation of mode `once` or `interactive` it checks at every step that a session of this sign-in is open ([part 4](lld-sign-in.md), 4). When the last one ends, the grant ends with it, together with its plans and tokens, and K06 hears of it (`k02.task-grant.closed`, reason `session_ended`). So an agent never acts for a person who has signed out. Under a `standing` delegation the grant goes on to its own end. For scheduled runs the mandate is a fire of the person's signed standing order ([part 2](lld-task-plans.md), 6).

**Checks at every agent exchange** (any failure → uniform `invalid_grant`, reason only in K13):

1. The proof is for this request and signed with the key of a known, running runtime; `iat` ≤ 60 s, `jti` not seen.
2. Runtime not expired, its version still admitted (K04, cached ≤ 60 s).
3. Agent definition `active`; `revoked_before` not after token time.
4. Owner and responsible person `active`, or one of them inactive for less than the area's grace period while the other is active (1); qualification and oversight reviews not overdue.
5. Delegation `active` (2).
6. Delegator `active` and in the agent's area; with mode `once` or `interactive` a session of theirs is open.
7. Requested scope ⊆ task grant ⊆ delegation scope ⊆ agent's allowed scopes. What the agent may do is read at the exchange: its scopes can have become fewer since the delegation was given, and the check at that time (2) proves nothing any more. The task grant is **mandatory**: a delegation alone never yields a token. **Condition for building this exchange:** K02 repeats the ends of delegations after a restore (last section, "Deviations"). Without that, a backup brings back what somebody has ended, and this check would find it `active`.
8. Requested audience allowed for the scope; area in delegator's and agent's areas.
9. K13 accepts the entry (I-03); otherwise `503` halted.
10. `plan_step` names a step of a signed, open plan of this grant and runtime; audience, scope and target equal the step's; no token was issued for this attempt yet; for attempt 2, `retry_of` names a `t.step` entry with `failed` for attempt 1, and a write step is not `unresolved` ([part 2](lld-task-plans.md), 5).

**The end of a runtime.** K06 stops it with its session. It is killed by the owner of the agent, the responsible person or an administrator, and by K02 when the agent is suspended or retired, when its deployment is withdrawn, and when K14 halts the agent, its area or the installation. At `expires` it ends by itself. Its grants and plans end with it, and the revocation list has it.

---

## 4. Who may do what

| Who | May |
|---|---|
| Everybody in the area | See active agents, an organisational one only if they may use it; delegate; have a personal instance; propose an agent, which they then own |
| Owner | Change everything, hand the agent over, switch it on and off, retire it, put it into operation, record its reviews; see and revoke what others delegate to it |
| Responsible person | Suspend the agent and switch it on again, kill its runtimes, list or withdraw its deployments, record the oversight; see and revoke what others delegate to it |
| Administrator of the area | `identity.read`: see everything of the area. `identity.manage`: change everything but the people, and propose other people. `identity.approve`: be the second person ([part 3](lld-service-accounts.md), 3, and section 1) |
| K06, K07, K21 | With their certificate what they need to run a session, or to find who answers for an agent |

The rights of the owner, the responsible person and whoever has delegated come from the entry itself, so no rule of an area can take them. K02 asks K03 only when somebody is none of these: action on the `IdentityScope` of the area (K03 LLD 4.1), which the default rules give to the group `area-admins`. What somebody may not see is not found, and looks the same as what does not exist. Nobody does any of this with the token of an agent.

**States of an agent**

| Change | By | Needs |
|---|---|---|
| New `draft` | Its owner, or an administrator | Owner and responsible person active in the area; scopes that follow a pattern of K03; a ceiling that the area allows; running time at most 24 h |
| `draft` or `suspended` → `active` | Owner, responsible person, administrator | An entry at K04 (`admission_ref`) that is admitted in the area, allows the ceiling and the running time (an admission that names no running time allows every one, K04 LLD 3), and is `organisational` exactly if the agent has a service account; owner and responsible person active; a review of the qualification; no review overdue |
| `active` → `suspended` | The same, or K02 after a failed review | |
| → `retired` | Owner, administrator | Nothing; it is the end. Its delegations are revoked, its deployments withdrawn |

A change of an active agent needs the same as switching it on. When an area becomes stricter, nobody has to touch its agents: what an agent may be allowed counts when somebody asks for it, and at work the lowest of all limits holds. Whoever suspends or retires an agent ends its runtimes, and the revocation list has the agent. K04 can take an admission back at any time; the agent then stops at the next check, within 60 s, and goes on when it is admitted again.

**Reviews** (EU AI Act, Art. 14 and 26)

| | Qualification | Oversight |
|---|---|---|
| Question | Has the responsible person the competence, training and authority to oversee this agent? | How has the agent worked since the last review? |
| Recorded by | Owner or administrator, never the responsible person about themselves | Responsible person, owner or administrator |
| Due | Before the first activation, then after each interval; when somebody else becomes responsible, within the grace period (1) | An interval after the first activation, then after each interval |

The interval is that of the area, at most 180 days. `passed` counts for the whole interval, `conditions` for a shorter time that the reviewer sets, and `failed` suspends the agent. The definition has the dates of both. An overdue review stops the agent (check 4) until somebody records one.

**Deployments.** One definition can be in operation several times.

- With `manifest_hash` a deployment stays with one version. Without it, it follows the version whose admission is in force at K04; a runtime keeps the version it started with.
- An agent that K04 has admitted as `personal` has one production deployment per person, which only this person creates, lists or withdraws (K01 LLD 2.7). Every other one is put into operation by the owner or an administrator, without a person.
- `handle` is the address in the agent directory (K04 LLD 3.3), unique in the installation; `listed` says whether the directory shows it.
- `admitted` and `pending_admission` are not stored: they are what K04 says when somebody looks. Only `withdrawn` is K02's own, and final.

**How far an agent goes by itself.** The autonomy of a token (`aut`) is the lowest of four: the delegation, the agent's ceiling, that of the area and that of the admission. The running time of a runtime is the shorter one of the agent and its admission.

**Rules of an area** (`agent_rules` in the configuration)

| Rule | Default | Limit |
|---|---|---|
| `autonomy_ceiling` | `unattended` | |
| `grace_days` | 7 | 0 to 30 |
| `review_days` | 180 | 1 to 180 |
| `delegation_days` | 90 | 1 to 90 |
| `confirmation_days` | 30, with class B at most 7 | 1 to 30 |

**Changes at the same time.** Every definition has a revision, and a change names the one it is based on (`If-Match`). If somebody else was faster, nothing is changed and the answer is `409`.

**Evidence.** A change that a person makes here has its entry before it takes effect: the entry is written inside the transaction, and without K13 nothing is changed (I-03). What follows from something else, such as somebody leaving or a date that passes, takes effect at once and is proven afterwards, like every change of the directory (part 1, 7.2).

---

## 5. Deviations

| Difference to the design | Why | Until |
|---|---|---|
| Built are agents with their states, their reviews and the facts about them (4), and delegations (2) without their confirmation. Everything else in this part answers `501 k02.unavailable.not_built`: `confirmDelegation`, reassignments, deployments, runtimes, and every agent with a service account | One piece after the other | They are built |
| As soon as the owner or the responsible person is not active in the area any more, K03 hears `responsible_inactive`, and the agent stops. There is no grace period, and K21 gets no finding | The period makes sense only with a reassignment that can end it | Reassignments are built |
| The scopes of an agent follow only the patterns that the platform is shipped with; those of app packages are refused | They hold only while K04 has admitted the package, and K03's catalogues do not say for which kinds that is so | The catalogues say it |
| A standing delegation stops at its first review, because nobody can confirm it; the person has to delegate again. Nobody hears of the review in advance, and an expired delegation has no entry in the evidence chain | The confirmation, `k02.delegation.review-due` and the entry `expired` belong together | They are built, next |
| A delegation of mode `once` does not end with its task grant | There are no task grants | They are built |
| After a restore a delegation is `active` again that somebody has ended since the backup. Until task grants exist, no token can come from it | K02 does not repeat what the evidence chain has about delegations. It will do so at its start for the ends that people have decided (`delegator`, `responsible`, `admin`); the ends that K02 brings about follow from their causes: who has left or changed the area from the next comparison with the IDM (without a listing nobody finds that out, L02-19), and an agent that people have retired only when they retire it again. Ends with the reason `erasure` are never repeated from the chain: K02 proves them before they take effect, so they can stand although the person and the delegation are still there, because the database or a later call to K13 failed. An erasure that has taken effect is carried out again because K17 names it, and the ends come with it ([part 1](lld.md), 3.7). If the chain has lost entries, too, open standing delegations become overdue for review and the others end | It does; before any token can come from a delegation (3, check 7). No token comes from one either before K17 has said once after a start whom to erase again |
| Nobody hears in advance that a review becomes due | L02-15 ([part 1](lld.md), 11) | It is decided |
