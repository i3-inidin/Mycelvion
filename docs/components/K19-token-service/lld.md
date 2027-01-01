# K19 Token service: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k19-action-token.openapi.yaml`](../../../contracts/k19-action-token.openapi.yaml), [`k19-action-token.schema.yaml`](../../../contracts/k19-action-token.schema.yaml), [`k19-events.asyncapi.yaml`](../../../contracts/k19-events.asyncapi.yaml), [`k19-errors.yaml`](../../../contracts/k19-errors.yaml); the decision of K11 it verifies: contract `k11.decision.v1` ([K11 LLD](../K11-action-gateway/lld.md) 3.3); evidence types `h.token.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Token

```json
{
  "typ": "mycelvion-action+jwt", "alg": "ML-DSA-65", "kid": "k19.action-token/main@4"
}
{
  "iss": "spiffe://customer-a/k19",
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
  "epoch": 1797253001,
  "iat": 1797253262, "exp": 1797253442
}
```

| Claim | Comes from |
|---|---|
| `iss` | The identity of K19 in its certificates, so nobody has to configure it |
| `sub`, `act`, `area`, `del`, `stp` | The access token K11 forwards (audience `k19`, exchanged from the agent's step token). The decision of K11 has to say the same |
| `cnf` | The key of the agent's runtime, which K11 names in its request. The forwarded token cannot say it: an exchange binds a token to the key of whoever asked for it (RFC 9449), here K11. K11 has checked the agent's proof with this key when it took the declaration, and nobody but K11 compares `cnf` again, before it executes |
| `purpose` | The call; the decision of K11 has to say the same |
| `action`, `tool`, `target`, `mode`, `params` | The signed decision of K11. `mode` is `write` for every action that is not a read, so also for the access modes `change` and `delete`. `params` is the SHA-256 over the RFC 8785 canonical JSON of the normalised parameters (K11 LLD 2.2) |
| `decisions`, `versions` | The signed decision of K11: decision of K03, reservation of K16, approval if a rule demanded one, versions of policy and rulebook |
| `retry_of` | The request, only for attempt 2 (3.2) |
| `epoch` | The ledger (6) |
| `exp` | The earliest of: 180 s; the lifetime the decision allows; the end of the forwarded token, which never outlives the step token, so neither its estimate nor the plan, the task grant, the delegation or the runtime (K02 LLD part 2, 4); the end of the reservation |

Tokens with a read frame (`mode` `read`, claim `frame`) are part of the format, but nobody can ask for one yet (L19-2).

---

## 2. Lifecycle

```mermaid
stateDiagram-v2
  [*] --> reserved: issue (sealed in K13 before it is signed)
  reserved --> consumed: K11 consumes
  reserved --> invalid: expiry, revocation, new epoch
  consumed --> [*]
  invalid --> [*]
```

There is no way back into `reserved`. A token is used up by one transaction in the ledger, so two instances of K19 never both say yes.

---

## 3. Issue

### 3.1 Order

K11 calls `issue` with its signed decision, the question it asked K03, the key of the runtime and the access token (audience `k19`). A check that fails ends the request; nothing is stored before step 6.

| | Step | If not |
|---|---|---|
| 1 | The caller is K11, the access token is valid and names a plan step; no halt applies to installation, area, agent or run. A halt in observation counts too (K14 LLD 3.4) | `forbidden.*`, `halted.*` |
| 2 | The decision is signed with `k11.decision`, not older than 60 s, and names the same person, agent, delegation, area, purpose and plan step as the access token and the call; its target is that of the step. The question to K03 is about the same action and target. No halt applies to the action type or to the tool; a halt names a tool without its version and covers all of them (K14 LLD 2) | `k19.forbidden.decision`, `halted.*` |
| 3 | K03 answers `allow` to K19 | `k19.forbidden.denied` |
| 4 | The reservation is `open` at K16 | `k19.forbidden.reservation` |
| 5 | At least 10 s are left until `exp` | `k19.forbidden.too_late` |
| 6 | The ledger takes the token as `reserved`; the attempt has none that left K19 (3.2) | `k19.conflict.step_taken`, `k19.conflict.outcome_unresolved` |
| 7 | K13 confirms `h.token.issued` | `k19.halted.evidence` |
| 8 | K18 signs with `k19.action-token` | `k19.halted.keys` |
| 9 | No halt applies to anything the token can be revoked by, now with its signing key. The ledger marks the token as given out, if it is still open, its epoch still counts and nothing it depends on was revoked since step 1 (5.2) | `halted.*`, `k19.conflict.token_state` |

**Why K03 is asked again:** K19 should not have to believe K11 that K03 agreed. A decision of K03 cannot be looked up, and K03 answers a question about a step from the step's own token. So K19 puts the same question with its own token of the person. This is stricter than comparing an earlier answer: a right that was withdrawn meanwhile counts. K03 also checks once more that the plan step is open and allows action and target (K03 LLD 3.1).

**Tokens for the deciding components:** K19 exchanges the token it was called with for one for K03, K13 and K16, with the same person, agent and step ([K02 LLD part 2](../K02-identity/lld-task-plans.md), 4.4).

### 3.2 One token per attempt

- An attempt of a plan step gets one token that leaves K19, whether it is used or not. After that every other request for the attempt is `k19.conflict.step_taken`.
- A request that ended before step 9 has given nothing out. A later decision for the same attempt takes its place; the entry `h.token.revoked` with reason `replaced` closes the earlier token.
- As soon as the second attempt has asked, the first gets no token any more.
- The same `Idempotency-Key` with the same request gets the same token once more: same `jti`, same claims, a new signature. It stays one entry in K13, in the run of the first try. K19 stores the claims, never the token, so nobody can take one out of the database.
- **Attempt 2** names the `t.step` entry of the first attempt (`retry_of`). K11 has written that entry and says with its decision that the first attempt `failed`, or is `unresolved` on an idempotent tool (K11 LLD 3.1); K02 has checked the same before it issued a step token for attempt 2 (K02 LLD part 2, 5). What K19 knows itself is its ledger: as long as the token of the first attempt can still be used, the outcome is open and the answer is `k19.conflict.outcome_unresolved`. K11 revokes that token first.

---

## 4. Consume

K11 calls `consume` as its last check before the execution, with the hash of the parameters it is about to execute.

1. Halts are checked for everything the ledger knows about the token: area, agent, run, tool, action type, `jti` and signing key.
2. One transaction changes `reserved` to `consumed` under the lock of the token's row, if the token has left K19, has not expired, its epoch counts and the hash is the same. Otherwise nothing changes: a wrong hash gives `k19.conflict.mismatch`, everything else `k19.conflict.token_state`. A faulty request does not spoil a valid token (Sigillarch pattern).
3. `h.token.consumed` goes to K13 with the result, also for a refusal. Only then K11 gets its answer. The entry of a use is part of the transaction in step 2 (outbox, 7), so it cannot be forgotten.

If K13 does not confirm, the token is used up and the answer is a halt: K11 executes nothing. The same holds when the answer is lost. A failure costs an attempt, never a second execution. The entry of a token that was used up follows as soon as K13 answers again.

---

## 5. Revoke

### 5.1 Who

| Who | How | Which tokens | Reason |
|---|---|---|---|
| K11 | `revoke` | That of a declaration that was withdrawn or has ended | `withdrawn` |
| K14 | `revoke`, `revokeBulk` | All a halt applies to (K14 LLD 3.6) | `halt` |
| K02 | `k02.delegation.revoked` | Those under the delegation | `delegation_revoked` |
| K02 | `k02.runtime.stopped` | Those of the runtime | `runtime_stopped` |
| K02 | `k02.task-plan.closed` | Those of the plan | `plan_closed` |
| K02 | `k02.revocation` | Those of the person, agent, runtime, delegation or area whose access token was issued before the cut-off; for people the sign-in counts (K02 LLD 6.4) | `identity_revoked` |
| K18 | `k18.key.locked` | Those signed with this version of `k19.action-token` | `key_locked` |
| K18 | `k18.restore`, step `destruction_list_applied` | All, by a new epoch (6) | `restore` |

A delegation, a runtime or a plan that has ended does not come back. So its end also holds for an access token that was issued before it and comes later. A locked key needs no cut-off, because K18 signs nothing with it.

Every event has an effect once, and events of one kind have it in their order. An instance handles them only after it has compared its ledger (6), because a new revocation could hide that older ones are missing.

K11 and K14 can only give their own reason. Calls to revoke and to read work during every halt and without an access token (ADR-0038, I-23). An instance that has just started answers them as soon as it has compared its ledger (6); K14 repeats its order until then. K11 and K20 follow the halt state themselves, and K11 checks the step token again when it executes, so a halt or a revocation holds before its event arrives here.

### 5.2 Effect first, proof afterwards

A revocation must not wait for K13. One transaction changes the tokens, records the revocation and puts its entry and its events into the outbox; then the caller gets its answer. The outbox sends the entry `h.token.revoked` to K13 and the event to the verifiers, each until it succeeds. The two do not wait for each other: verifiers hear of a revocation also while K13 takes nothing. The health report shows what is waiting.

**Requests under way.** A request for a token that has begun must not slip through between two steps. Every revocation gets the next number of the ledger under an exclusive lock. A request notes the number at its start; at step 9 it takes the same lock shared and gets no token if a later revocation fits it. Revocations of K02 with a cut-off are compared by time instead, so they also hold for an access token that was issued before the cut-off and comes later.

A revocation that hits nothing has no entry and no event: most plans close without an open token.

### 5.3 For verifiers

K20 and K11 refuse a token that is revoked or of an earlier epoch. They follow `k19.events.v1`, which names every revoked token: a token does not say everything it can be revoked for, e.g. its run. At their start, and after they have lost events, they read `listRevocations`: the epoch and the revoked tokens that have not expired yet.

---

## 6. Epochs and restore

Tokens outlive a loss of the ledger for up to 180 s. Without a countermeasure a restored ledger could accept a token again that was used after the backup. So every token carries the epoch of the ledger, and a new epoch ends all tokens before it.

- An epoch is the time of its start in seconds since 1970, and always higher than every epoch the ledger or K13 knows. So a restored ledger cannot fall back to a number that was used already. The first epoch begins at the first start of the installation.
- **After every restore:** K18 announces `k18.restore`; K19 begins a new epoch before the crossings open again (K18 LLD 6.2), even if nothing seems to be missing. Nobody sends this event yet (12), so for now only the start finds a loss. What it cannot find stands below.
- **At every start:** each instance compares the ledger with K19's own entries of the last 70 minutes in K13, over all epochs of the evidence chain (K13 LLD 5.1). An entry `h.token.issued` without a token, `h.token.consumed` for a token that is still open, or `h.token.revoked` with a higher number or a later epoch than the ledger's shows that data was lost, whatever the reason. Then K19 begins a new epoch. Until the comparison has succeeded, every operation answers `k19.halted.evidence`, and the instance is not ready.
- **When the evidence chain has lost entries too**, it cannot show what the ledger lacks, and a ledger from the same backup fits what is left. So the ledger keeps the epoch of the evidence chain in which its own has begun. At every start the instance compares it with the epoch in which K13 takes entries now. If they differ, K19 begins a new epoch. Only the number counts and no clock, neither that of K13 nor that of K19. As long as K13 knows of an epoch it does not give its number again (K13 LLD, L13-9), and the last one counts, however often the chain has begun anew. The new epoch keeps that number, so the next start and the other instances begin none. When K13 does not say in which epoch it is, the instance stays closed as in every comparison that fails. Tokens that were issued between the beginning of the chain and the start of K19 end as well, although nothing of them is lost.
- The ledger changes before K13 hears of it, never the other way round. An instance that starts beside others therefore never finds a difference that is none. If several start at once, one of them begins the epoch.

What a new epoch does, in one transaction:

- It ends every token. One whose use is proven becomes `consumed`, all others `invalid`.
- The attempts of lost tokens count as taken. A plan lives at most 60 minutes, so no step gets a second token because of a restore. Only a token that the restored ledger knows, and that had not left K19 there, makes room for another one; it was never used, because a use is proven before K11 learns of it.
- It is also a cut-off for access tokens from before it. Revocations can be lost with the data, and K02 does not send them again.

**What stays unseen**, as long as K18 does not announce a restore:

- **Everything came back from one backup, and K13 got no checkpoint from outside.** Then K13 sees no loss either and goes on in the same epoch (K13 LLD 6.1, step 1), and so does K19. A token that was used or revoked after the backup counts again until its own end, at most 180 s. The operator keeps checkpoints outside for this and names them to K13 before its start ([Restore from a backup](../../operations/restore.md), section 1 and step 5).
- The evidence chain is whole, and a revocation had not reached K13 yet (L19-7).
- The evidence chain is whole, and K19 has issued, used and revoked nothing in the last 70 minutes.

If the copy is older than an epoch, K19 then goes on with a number that K11 and K20 take for outdated: they refuse its tokens, and nothing happens twice. The next restore that is announced repairs it. An instance that runs while somebody puts its database back without K18 compares it only at its next start; whoever does that has to restart K19.

A new epoch is a revocation with scope `installation` and reason `restore`; the entry and the event `k19.epoch.changed` name the new epoch.

---

## 7. Ledger

PostgreSQL through `libs/go-store`, with synchronous replication (K18 LLD).

| Table | Content |
|---|---|
| `ledger` | One row: the epoch, the number of the last revocation, and the epoch of the evidence chain (6). Its lock orders revocations and the tokens that enter or leave |
| `token` | `jti`; plan, step and attempt; state and reason; whether it has left K19; epoch, start and end; the claims; what it can be revoked by (people, agents, runtimes, delegation, area, run, action, tool, signing key) with the times of access token and sign-in; key and hash of the request. Of a token that was lost and came back (6), only what K13 has about it |
| `revocation` | Number, scope, target and cut-off of the revocations of the last hour, for requests under way and for access tokens from before a cut-off |
| `outbox` | Entries for K13 and events that are not sent yet |

A unique index allows one token per attempt that is open or has left K19. Every instance deletes from time to time what is over: tokens a day after their end, revocations after an hour, which is longer than an access token lives. The chain keeps what happened. The ledger has pseudonyms, hashes and names of tools and targets, no parameters and no token.

---

## 8. Errors

The shared reasons (ADR-0042) and those of [`k19-errors.yaml`](../../../contracts/k19-errors.yaml), which say what to check first. K11 learns only the class of a refusal; the check that failed is in the log and the entry in K13. `k19.halted.*` means that nothing was decided and no token left.

---

## 9. Operations, failure cases, tests

| Item | Value |
|---|---|
| Unit | `k19-token` (Go), certificate `k19`; ≥ 2 instances, stateless besides the ledger |
| Latency | Issue p95 ≤ 50 ms of its own (without the calls to K02, K03, K13, K16 and K18), consume p95 ≤ 10 ms of its own (without K13) |
| Database, K02, K03, K13, K14, K16 or K18 unavailable | Halt: no token, no use. Revoking needs only the database, once the instance has compared its ledger |
| K13 unavailable | Revocations hold; their entries wait and are shown. An instance that starts answers nothing before K13 does (6) |
| Events of K02 or K18 unavailable | Shown in the health report. K11 checks the step token itself at the execution |

Tests: every decision reference missing or mismatched; a decision that is altered, too old or signed with another key; token for a step outside the plan; second token for one attempt; retry with the first token still open; parameter change after decision; `exp` capped by each of its limits; one use under concurrency, with two instances and a database that drops connections; no token without its entry in K13; revocation between any two steps of an issue; each source of a revocation; each kind of loss at a restore; a halt in observation; expiry; generated sequences of all operations compared with a model of the lifecycle.

---

## 10. Threats and countermeasures

K19 is part of the action path (guideline 6.1, OWASP ASVS level 3).

| Threat | Countermeasure | Test |
|---|---|---|
| K11 is faulty or taken over and asks for a token nobody allowed | K19 asks K03 and K16 itself, with the token of the person; without a valid step token of an agent there is nothing to ask with | Denial by K03 after an `allow` of K11 |
| A decision is reused for another step, person or action | The signature of K11 covers all of them; each is compared with the access token; one token per attempt | Every member changed, one at a time |
| Double use by a repeated or parallel request | One transaction with the locked row decides; an answer that is lost counts as used | Concurrent use with several instances |
| Double use after the ledger was lost or restored | Epoch, comparison with K13 at every start, also with the epoch of the chain, lost attempts count as taken | Ledger set back to every earlier state; ledger and chain set back together |
| A token leaves although it was just revoked | Number of the revocation and lock (5.2) | Revocation at every step of an issue |
| Reading the database gives a usable token | The token is never stored; a new signature needs K18 and the certificate of K19 | – |
| A forged token | ML-DSA-65 with a key that only K18 holds; each verifier checks it with the published keys | K11 and K20 |
| Another component asks for or uses tokens | Callers per operation, by certificate | Contract test of the unit |

---

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L19-1 | Tokens to external targets that verify them themselves | Publish the keys via K18 (`GET /v1/jwks/k19.action-token`) and the claims schema |
| L19-2 | Read frames for bulk reads through K11 | Only for tool calls that read from targets; K09 reads do not need action tokens. The decision of K11 names no frame yet; both follow when it is decided how an agent reads with a tool (K11 LLD, L11-9); that is no action type (K04 LLD 2.1) |
| L19-3 | K11 names the key of the runtime (1) | K02 could keep it in the actor of an exchanged token; then the member of the request goes |
| L19-4 | ADR-0038 has K19 compare `retry_of` with K13. Without a token K13 shows an entry only to the component that wrote it, and with one only to auditors and the person (K13 LLD 5.1) | K13 lets K02 and K19 read entries of the type `t.step` by their number. For K19 the gain is small, because the entry and the statement about it both come from K11 |
| L19-5 | K18 cannot see when K19 has revoked after a restore: it does not follow `k19.events.v1` | K18 follows `k19.epoch.changed` before it reports `tokens_revoked` |
| L19-6 | The ledger keeps pseudonyms of people until a day after the end of a token, and K19 is not in the registry of the components that keep data of people (K17 LLD 2) | K17 names K19 among those it does not ask: what the ledger says about a person is in the evidence chain too, and after a day nothing of it is left. To delete it earlier could give a plan step a second token |
| L19-7 | Only the database is put back, and the evidence chain is whole. A revocation whose entry was still waiting in the outbox when the units stopped is then lost, and nothing shows it. Its token counts again until its own end, at most 180 s, and an access token from before its cut-off until its own | The announcement of K18 (5.1), which begins a new epoch in any case. Until then the time helps: after a restore that takes longer than an access token lives, neither is left |

---

## 12. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| K18 announces a restore (5.1, 6) | K19 follows the event, but nobody sends it. K19 finds a loss only when it starts | The restore as a run of K18 is not built (K18 LLD) |
| Latency (9) | Not measured yet; `requests.duration` and `calls.duration` have it for every operation | Needs a load test of the whole action path |
