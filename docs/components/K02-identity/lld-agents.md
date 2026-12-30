# K02 Identity: low-level design, part 5: agents and what people let them do

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.1 (moved here from part 1, sections 5.3, 5.5 and 6.5) |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-task-plans.md](lld-task-plans.md) · **Part 3** [lld-service-accounts.md](lld-service-accounts.md) |
| **Contracts** | [`k02-identity.agents.yaml`](../../../contracts/k02-identity.agents.yaml) with [`k02-identity.agents.schemas.yaml`](../../../contracts/k02-identity.agents.schemas.yaml), [`k02-identity.delegations.yaml`](../../../contracts/k02-identity.delegations.yaml); evidence `k02.agent`, `k02.delegation`, `k02.runtime` |
| **Decisions** | [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0022](../../decisions/ADR-0022.md) (access modes) |

---

## 1. Owner or responsible person leaves

An agent must never depend on one person's employment to stop safely, nor run on without anyone answerable for it.

1. When the owner or the responsible person of an agent definition becomes `suspended`, `deprovisioned`, or leaves the agent's area, K02 sets `orphaned_since` on the definition (evidence `k02.agent`, change `orphaned`) and raises a K21 obligation to the area administrators and to the other of the two.
2. **Grace period** per area (default 7 days, at most 30): the agent keeps working while the other of the two is active. If both are inactive, or the grace period ends without reassignment, check 4 of section 3 fails and the agent stops; its delegations stay, so it resumes after reassignment.
3. **Reassignment:** an area administrator proposes a new owner and/or responsible person (`POST /v1/agents/{agent}/reassignments`, with a reason); a second area administrator confirms (four eyes, never the proposer, never with an agent token). The new person must be active in the agent's area. Evidence `reassignment_proposed` and `reassigned`. While the owner is active, the owner may hand over directly with `PATCH /v1/agents/{agent}`.
4. Personal instances (K01 LLD 2.7) end with their person; they are never reassigned.
5. Service accounts follow the same rules for owner and deputy, without grace period when both are gone ([part 3](lld-service-accounts.md), 3).

---

## 2. Delegation lifecycle

- **Create:** only the person who delegates, for themselves and to the agent that acts for them, authenticated directly (not via an agent token) with a sign-in at most 5 minutes old, through K01 or the API. The hash of that sign-in assertion is stored with the delegation and in its K13 entry. Scope ⊆ agent's allowed scopes, each resource from the closed pattern list of K03 (LLD 3.2, `scope_patterns` in `k03-catalogues.yaml`); autonomy ≤ ceiling; reason mandatory. The person's own confirmation is sufficient; no second person is involved. Other kinds of delegation (on behalf of someone else, by an administrator, agent to agent) do not exist.
- **Review:** at `review_due` the delegator is asked through K01 to confirm, again with a fresh sign-in; without confirmation the delegation stops working (no silent extension). All delegations of a person that are due within the next 7 days are reviewed together in one fresh sign-in (`POST /api/v1/me/delegations/reviews`); each is confirmed or ended individually and evidenced on its own.
- **Revoke:** by the delegator, the responsible person, an admin of the area, K17 (erasure) or automatically when the delegator is deprovisioned. Revocation is immediate for new exchanges; existing tokens run out within 2 min, or at once via the revocation list ([part 1](lld.md), 6.4).

---

## 3. Agent runtime starts and acts

```mermaid
sequenceDiagram
  participant R as Agent runtime
  participant K02 as K02 token service
  participant K04 as K04 registry
  participant K13 as K13
  participant K18 as K18
  R->>R: generate key pair (ML-DSA-65) in memory
  R->>K02: POST /v1/runtimes (deployment, public JWK), mTLS with the deployment's K22 certificate
  K02->>K02: definition active, owner and responsible active, reviews not overdue
  K02->>K04: deployment admitted?
  K02->>K13: k02.runtime.started
  K02-->>R: runtime id, expires
  Note over R,K02: task grant for a mandate, then POST /v1/task-plans (part 2)
  R->>K02: /token: token exchange, subject_token = delegation reference, actor_token = JWT signed by runtime key, plan_step, DPoP
  K02->>K02: checks 1-10 (below)
  K02->>K18: sign
  K02->>K13: k02.token.exchange
  K02-->>R: step token (single use, ≤ 30 s or 180 s, aud, scope, del, stp, cnf)
```

**Checks at every agent exchange** (any failure → uniform `invalid_grant`, reason only in K13):

1. Actor token signed by a known, running runtime's key; `jti` not seen; `iat` ≤ 60 s.
2. Runtime not expired, deployment admitted (K04, cached ≤ 60 s).
3. Agent definition `active`; `revoked_before` not after token time.
4. Owner and responsible person `active`, or one of them inactive for less than the area's grace period while the other is active (1); qualification and oversight reviews not overdue.
5. Delegation exists, not revoked, `valid_from ≤ now < expires`, not past `review_due` by more than the grace period (default 0).
6. Delegator `active`, `revoked_before` respected.
7. Requested scope ⊆ task grant ⊆ delegation scope ⊆ agent's allowed scopes. The task grant is **mandatory**: a delegation alone never yields a token.
8. Requested audience allowed for the scope; area in delegator's and agent's areas.
9. K13 accepts the entry (I-03); otherwise `503` halted.
10. `plan_step` names a step of a signed, open plan of this grant and runtime; audience, scope and target equal the step's; no token was issued for this attempt yet; for attempt 2, `retry_of` names a `t.step` entry with `failed` for attempt 1, and a write step is not `unresolved` ([part 2](lld-task-plans.md), 5).

For `interactive` and `once` delegations the `subject_token` is the person's current access token (from K01) instead of a delegation reference; the delegation and the grant for this request are still required. An agent therefore never acts for a person who has signed out. For scheduled runs the mandate is a fire of the person's signed standing order ([part 2](lld-task-plans.md), 6).
