# K19 Token service: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.3 (retry of idempotent unresolved writes, ADR-0034; plan steps, 180 s cap, retry, [ADR-0020](../../decisions/ADR-0020.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k19-action-token.openapi.yaml`](../../../contracts/k19-action-token.openapi.yaml), [`k19-action-token.schema.yaml`](../../../contracts/k19-action-token.schema.yaml), [`k19-events.asyncapi.yaml`](../../../contracts/k19-events.asyncapi.yaml); evidence types `h.token*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Token

```json
{
  "typ": "mycelvion-action+jwt", "alg": "ML-DSA-65", "kid": "k19.action-token/main@4"
}
{
  "iss": "https://k19.customer-a.mycelvion.example",
  "jti": "0193e1…",
  "sub": "p-01jx7k3m9q2w5e8r1t4y6u0i3o",
  "act": { "sub": "a-01jx7m2c4v6b8n0m1k3j5h7g9f", "rt": "0193c9a2-…" },
  "cnf": { "jkt": "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I" },
  "area": "finance",
  "purpose": "act-on-behalf",
  "del": "0193c9a1-…",
  "stp": { "pln": "0193c9a4-…", "n": 3, "att": 1, "tgt": "erp:company-01" },
  "action": "payment.create",
  "tool": "erp-payments@3.2.0",
  "target": "erp:company-01",
  "mode": "write",
  "params": "sha256:9f2c…",
  "decisions": { "k03": "0193e0…", "k16": "0193e0…", "k11": "0193e0…", "approval": null },
  "versions": { "policy": "4.2.7f3a", "rulebook": "12" },
  "epoch": 3,
  "iat": 1797253262, "exp": 1797253442
}
```

| Claim | Rule |
|---|---|
| `sub`, `act`, `cnf`, `area`, `del` | From the access token K11 forwards (audience `k19`, exchanged from the agent's token); never from the body |
| `stp` | The plan step of the declaration; the step's action, tool and target must equal the declaration's (ADR-0020) |
| `retry_of` | Only on the step's second attempt: the `t.step` entry of the failed first attempt, or of an unresolved first attempt on an idempotent tool (ADR-0034) |
| `action`, `tool`, `target` | From the K11 declaration that the decisions refer to |
| `params` (writes) | SHA-256 over the RFC 8785 canonical JSON of the normalised parameters (K11 LLD 2.2) |
| `frame` (reads, instead of `params`) | Resource pattern and budget (`max_calls`, `max_items`) |
| `decisions` | IDs of the K03 decision, K16 reservation, K11 rulebook decision, and approval if the rulebook referred |
| `epoch` | Current ledger epoch; older epochs are invalid |
| `exp` | The plan step's estimate; per action type configurable from 10 s to 180 s; never later than the expiry of the delegation, the task grant, the plan or the runtime |

## 2. Lifecycle

```mermaid
stateDiagram-v2
  [*] --> reserved: issue (sealed in K13 first)
  reserved --> consumed: K11 consume (atomic)
  reserved --> invalid: expiry, revoke, halt, restore epoch
  consumed --> [*]
  invalid --> [*]
```

For reads with a frame, `consumed` is replaced by a counter: each use decrements the budget; at zero the token becomes `invalid`.

## 3. Issue

1. K11 calls `POST /v1/tokens` with the declaration ID, the plan step, decision references and, for a retry, `retry_of`, and the access token (audience `k19`); K11 is recognised by its K22 certificate.
2. K19 checks: halt state (K14); the access token (K02 verifier); each decision reference: K03 decision `allow` for the same principal, agent, action, resource, not older than 60 s; K16 reservation `open`; K11 rulebook decision `allow` (signed by K11 with key `k11.decision`, K11 LLD 3.3) over the same parameter hash; approval present if the rulebook referred; the plan step is open in K02 and has no action token for this attempt; for attempt 2, `retry_of` names a `t.step` entry with `failed` for attempt 1 (an `unresolved` write is refused with `409 k19.conflict.outcome_unresolved` until the K11 observer has resolved it).
3. K19 sets `exp` to the earliest of the step's estimate (capped at 180 s), the action type's lifetime, the delegation's `expires`, the task grant's and plan's expiry and the runtime's expiry. If that leaves less than 10 s, it refuses with `403`, because one of them is about to end.
4. K19 writes the token row (`reserved`) and `h.token.issued` to K13 in that order; only after K13 accepts does K18 sign and K19 return the token (seal before issue).

## 4. Consume

`POST /v1/tokens/{jti}/consume` by K11 only (mTLS identity `k11`), with the parameter hash K11 computed itself. K19 performs one compare-and-set: state `reserved`, not expired, epoch current, hash equal → `consumed`. Any mismatch returns `409` without changing state (a faulty request does not invalidate a valid token, Sigillarch pattern). Writes `h.token.consumed`.

## 5. Revoke

By K11 (declaration withdrawn), K14 (halt with scope token, agent, task, area, installation), K02 (delegation revoked, task grant or plan closed, runtime killed), K18 (key locked). Revocation sets `invalid` and publishes `k19.token.revoked`; K11 and K20 also check K14 state, so a halt is effective even before the event arrives.

## 6. Restore

After a restore of K19's database, the restore procedure (K18 LLD) increases the epoch before K19 opens. All tokens with an older epoch are invalid, so tokens issued after the backup and before the failure can never be consumed twice.

## 7. Operations, failure cases, tests

| Item | Value |
|---|---|
| Instances | ≥ 2, PostgreSQL with synchronous replication |
| Latency | Issue p95 ≤ 50 ms (excluding K13 and K18), consume p95 ≤ 10 ms |
| K13, K18 or K14 unavailable | Halt (no issue) |
| Tests | Every decision reference missing or mismatched; token for a step outside the plan; second token for one attempt; retry without or with a wrong failure entry; retry of an unresolved write; parameter change after decision; `exp` capped by step, delegation, task grant, plan and runtime; double consume under concurrency; restore epoch; expiry; revoke by halt |

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L19-1 | Tokens to external targets that verify them themselves | Publish JWKS via K18 `k18.verification-keys.v1` and the claims schema |
| L19-2 | Read frames for bulk reads through K11 | Only for tool calls that read from targets; K09 reads do not need action tokens |
