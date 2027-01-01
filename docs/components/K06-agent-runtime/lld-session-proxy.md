# K06 Agent runtime: low-level design, part 2, the session proxy

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Part 1** | [lld.md](lld.md): sessions, modes, rule of two, triggers |
| **Contracts** | [`k06-session.openapi.yaml`](../../../contracts/k06-session.openapi.yaml), [`k06-session.schemas.yaml`](../../../contracts/k06-session.schemas.yaml) (`k06.session.v1`); the operations it passes on are those of [`k02.identity.v1`](../../../contracts/k02-identity.openapi.yaml), [`k09.retrieval.v1`](../../../contracts/k09-retrieval.openapi.yaml), [`k10.model.v1`](../../../contracts/k10-model.openapi.yaml) and [`k11.action.v1`](../../../contracts/k11-action.openapi.yaml) |

---

## 1. Who talks to whom

The agent program in a sandbox reaches one address: a unit `k06-proxy`. Both sides know each other without a certificate in the sandbox:

| Side | Proves itself with | Checked by |
|---|---|---|
| Session proxy | Its K22 certificate `k06-proxy`, in TLS 1.3 with `X25519MLKEM768` | The agent program, against the trust anchors that it got at the claim |
| Agent program, first call | The one-time ticket that it got at the claim, and a proof with the key it has just made | The proxy, against the hash of the ticket in the row of the session |
| Agent program, every other call | A DPoP proof (RFC 9449) with that key, ML-DSA-65, good for one call and 60 seconds | The proxy, against the key in the row of the session |

This is the only contract of the platform whose callers have no certificate although they run inside the installation. A certificate would outlive the session and would be an identity of K06 in the hands of a program that reads untrusted text. The key of the runtime is neither: it exists in one process, and K02 forgets it with the session (I-22). ADR-0038 has no form for such a caller. The contract does it as the token endpoint of K02: `security: []`, and every operation demands the header `DPoP` and checks it itself before anything else happens.

Controller and proxy are units of one program with one database. They meet only there, so every instance of the proxy can serve every sandbox, and an instance can stop at any time. The proxy never asks K02 for a runtime or a task grant, and it never sees a token of a person (part 1, 2.3 and 3.2).

### 1.1 How the proxy knows a sandbox

1. The controller makes a ticket of 256 random bits for the session, keeps its hash, and gives the ticket to the runtime of the sandboxes with the claim. Nobody else gets it.
2. The sandbox of this claim makes its key pair and calls `openSession` with the ticket and a proof of the key. The proxy compares the hash, writes the key into the row of the session and marks the ticket as used. Without this call the session ends 30 seconds after the claim.
3. From then on the key is the session. Every call has a new proof of it, for one address and one use.

**What this proves:** the caller holds the ticket of exactly this session, was the first to use it, and has held the same key ever since. If a second key comes with the same ticket, one of the two is not the sandbox, so the session ends.

**What it does not prove:** that the caller runs in the sandbox, or that it is our agent program. For both K06 relies on the runtime of the sandboxes: it gives the ticket to nobody but the program of the claim, and starts only the image with the named digest (part 1, 1.1). Whoever controls this runtime or its host can therefore play the agent of a session. They get what that agent could do, step by step through the checks of section 3, and no other session.

Open point L06-5 (part 1, 11) is whether this way needs a decision record.

## 2. What a call contains

The sandbox sends no context of the platform. The proxy takes purpose, run and deadline from the row of the session and makes a step of its own in the trace. What the sandbox says about them does not count.

The proof names the method and the address where the call **ends**, because the component there checks it once more:

| Operation | Proof made for | Step token | Passed on to |
|---|---|---|---|
| `openSession`, `getNews`, `askPerson`, `signal`, `finish` | The proxy | none | – |
| `filePlan` | `fileTaskPlan` | none | K02 |
| `getStepToken` | `token` | none | K02 |
| `generate` | `generate` | audience `k10` | K10 |
| `retrieve` | `retrieve` | audience `k09` | K09 |
| `declare`, `execute` | `declare`, `execute` | audience `k11` | K11 |

The step token comes in a header of its own, `Mycelvion-Step-Token`; the proxy makes the `Authorization` header of it. The brief says the addresses. The sandbox cannot reach them; it only writes them into proofs. The proxy sends the proof on as it is, so nobody but the holder of the key can make a call, not even the proxy. A proof is used up when the call has been sent, so the proxy repeats nothing by itself.

## 3. Order of the checks

1. **Halt of the installation** (I-10), and whether the state of K14 is known at all.
2. **Proof** (all operations): form, age, address, first use; its key names the session. For a call to a crossing also the step token: signature, audience, time, revocation, bound to the same key. Whoever fails here gets `k06.forbidden.session` and no more, and no run is touched.
3. **Halt** of the area, the agent, and the tool for K11.
4. **Session:** not ended and not told to leave (`k06.conflict.ended`); no other call under way, and nobody it waits for (`k06.conflict.busy`).
5. **Plan:** the step token names a step of the session's newest plan whose turn it is, and the call is what the step says: crossing, kind, action, target, data class (`k06.forbidden.plan`). The crossing checks the same once more and consumes the token.
6. **Limits:** time and money left (`k06.conflict.used_up`). Steps count when a plan is filed: a plan that goes beyond the limit is refused as a whole.
7. **Rule of two:** section 4.
8. The call goes to the crossing with the certificate `k06-proxy`, the context of the session and the header `Mycelvion-Session`.
9. Result, marks and cost are written before the sandbox gets the answer. If that fails, it gets none.

A refusal of the proxy uses up neither token nor step. The program sees it as the result of the call and may go on without it (part 1, 4).

## 4. Marks

The row of the session has the three marks and the highest data class read. The profile of the agent, the smaller one of definition and admission, names at most two marks. A mark outside the profile cannot be switched on, so a third one never can.

| Call | Before | After the answer |
|---|---|---|
| `retrieve` | – | In the order of K09, each passage counts with its trust and its data class. One that would switch on a mark outside the profile, or whose data class is above that of the step, is left out and counted in `withheld`. The marks of all others are switched on |
| `declare` | Switches on `external_effect`, also when K11 then refuses | – |
| `execute` | The mark is on already | – |
| `generate` | Refused when its data class is below the highest that was read, because K10 chooses the model by it | – |

One call at a time: two reads that ran together could each find that the other mark is still free. A row in the database says which step is under way and until when; it is the lock for all instances. When an instance dies in the middle of a call, nobody knows what the crossing did, so the session ends with `failed`.

The first refusal of a kind goes to the evidence chain as `k06.session` with `blocked`, together with the event `k06.session.blocked`; state `blocked` lasts until the next step works.

## 5. Plans in rounds

An agent does not know its steps beforehand: what it reads next depends on what the model says. So a session works in rounds under one task grant, and every round has signed plans (K02 LLD part 2, 4: more work needs a new plan under the same grant):

1. A plan with one `model_call`. Its target names the task type and the data class, `k10:<task>/<data class>/<routing>` (K10 LLD 3.3), so it can be written only when it is known what goes into the call.
2. If the model wants to read or to act, a plan with these steps, one for each proposal, carried out one after the other.
3. Back to 1 with the results, until the model gives an answer or a limit is reached.

A session that nobody reads ends with a plan for the delivery (part 1, 4.2).

**Retry.** The program asks for the token of a failed step once more. The proxy looks up the evidence of the failure and asks K02 for the second attempt (ADR-0034). If K02 refuses, or the attempt fails too, the plan is closed with the outcome `failed`, and no later plan of the session may have a step with the same crossing, action and target: a new attempt needs a new mandate. The agent says to the person what was done and what was not.

**Refused** steps have no second attempt; the answer would be the same.

## 6. Waiting

| The session waits for | It learns it from | Meanwhile |
|---|---|---|
| The answer of the person | `sendMessage` of K01, through the database | State `waiting`, at most 24 h |
| The decision about a declared action | `k11.referral.changed` | State `waiting`, at most until the referral ends |
| Whoever asks in a front session | `sendMessage` of K01 | State `waiting`, within the time of the session |

The program holds a call of `getNews` open while it waits. A call that comes back empty is a sign of life: 30 seconds without one end the session with `failed`. Time spent waiting for a person does not count against the time of the session, except in front sessions.

After a confirmation the program declares the same action again. If the step token has expired meanwhile, it files a new plan for it first; the confirmation is bound to the values and not to the step (K11 LLD 3.4). When the task grant has ended while the session waited for its person, the news name a new one, for the request with which the person has answered.

## 7. End

`finish` hands in the outcome and the answer. The proxy writes the hash of the answer to the evidence chain, then stores the answer sealed with `k06.data`, then ends the session, and the controller closes what is open (part 1, 2, step 8). Without the entry there is no answer: the session ends with `failed`.

The session also ends without the program: by a stop, a halt, a limit, or because the right behind it ended. The sandbox is deleted, and from that moment every call of its key gets `k06.conflict.ended`.

## 8. Threats

| Threat | Answer |
|---|---|
| The agent follows instructions in a text it has read | Marks, profile and plan are checked outside the sandbox; what the model says is data for the proxy. Nothing in the sandbox can switch a mark off |
| The agent program itself is taken over | It holds one key for one session and can only do what the grant of this session allows, one step after the other, each one signed and in evidence |
| A sandbox speaks for another session | The key names the session; it cannot say another one |
| A ticket is stolen | It counts once and only until a key is bound. If the thief is first, the real sandbox gets a refusal and the session ends |
| A call goes around the proxy | The sandbox has no other way in the network (part 1, 1.1), and every crossing takes calls only from certificates in its contract |
| The proxy is taken over | It cannot make a proof for a session: K02 and the crossings check each one. It sees what passes through, so it is a unit of its own, apart from the controller, which gets grants |

## 9. Tests

Every operation with a proof for another address, an old one, a used one, another key; a ticket twice; a step token of another session, plan, step or attempt; every kind of call against a step of another kind; each mark with each profile, passages that are left out, the order of passages; a data class below what was read; two calls at a time, also at two instances; an instance that dies in a call; each limit at its edge; retry after each result; decisions and messages while the program waits; a halt before and during a call; evidence chain away at the answer.
