# K05 Assistant: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.3 (latency targets per question class, [ADR-0040](../../decisions/ADR-0040.md); assistant steps for agents, [ADR-0020](../../decisions/ADR-0020.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k05-assistant.openapi.yaml`](../../../contracts/k05-assistant.openapi.yaml), [`k05-events.asyncapi.yaml`](../../../contracts/k05-events.asyncapi.yaml); evidence types `f.question`, `f.answer` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Conversation service | Conversations, turns, streaming to K01 | Go, ≥ 3 instances |
| Planner | Query rewriting, task type, data class, follow-up resolution | Go + K10 (`classify`, small model) |
| Answer composer | Generation with structured claims | K10 (`answer`) |
| Verifier | Citation and support checks | Go + K10 (`classify`, small model) |
| Conversation store | Turns of open conversations, encrypted, TTL | PostgreSQL; data key per conversation (`k05.data`) |

---

## 2. Flow of a question

```mermaid
sequenceDiagram
  participant K01 as K01 access
  participant A as K05
  participant K12 as K12 personal memory
  participant K09 as K09
  participant K10 as K10
  participant K13 as K13
  K01->>A: question (conversation, token aud k05)
  A->>K13: f.question
  par
    A->>K12: personal preferences (own store only)
  and
    A->>K10: plan (rewrite, task, data class)
  end
  A->>K09: retrieval (rewritten query, purpose answer-question)
  alt no or weak evidence
    A-->>K01: abstain (reason class)
  else evidence
    A->>K10: compose (claims with passage ids, JSON schema)
    A->>A: verify citations (released in this run?)
    A->>K10: support check per claim
    A->>A: assemble answer, status, abstain if needed
    A->>K13: f.answer
    A-->>K01: answer (stream of verified claims)
  end
```

### 2.1 Planning

The planner resolves follow-up questions against the conversation ("and in 2025?"), produces up to three retrieval queries, sets the task type (`answer` by default; `summarise` if the question asks for a summary of named documents) and the data class of the request (the highest of the conversation so far). It also sets the question class for the latency budget (6, ADR-0040): `simple` for task `answer` with one query and a data class without live rights checks; `complex` otherwise. Planning uses only the question and the conversation, never retrieved content.

### 2.2 Composition

K10 receives: a fixed system instruction (answer only from the context, cite passage IDs per claim, say "insufficient" otherwise), the conversation, personal style preferences from K12 (formatting only, never facts), and the released passages in the untrusted `context` channel. Output format (JSON schema):

```json
{
  "claims": [
    { "text": "The framework contract runs until 31 March 2027.", "passages": ["0193d0…a1"] }
  ],
  "insufficient": false,
  "contradiction": null
}
```

### 2.3 Verification

1. **Citation check:** every passage ID must be one K09 released in this run. Claims with unknown IDs are dropped.
2. **Support check:** for each claim, a small model judges `supported`, `partial` or `unsupported` against its cited passages only. `unsupported` claims are dropped; `partial` claims are kept only if the area allows it (default: dropped).
3. **Contradiction check:** a contradiction exists if two released passages or statements with relation `contradicts` are both used, or the composer reports one. The sources on each side are ranked, in this order:
   1. A statement that `replaces` another beats the replaced one.
   2. Evidence within its validity beats evidence past it.
   3. Status: `authoritative` and `reviewed` (same rank) beat `proven`, which beats `proposal`.

   If one side ranks higher, the claims from the lower side are dropped, the answer is built from the higher side and lists the lower side under `differing` with status and date. If both sides rank the same, the answer abstains with reason `contradictory` and shows both sources under `conflicting`. Two originals that contradict each other always rank the same: the assistant never decides between source systems.
4. **Coverage:** if more than half of the claims are dropped, or nothing remains, the answer abstains with reason `insufficient`.

### 2.4 Status

| Evidence carrying the claims | Answer status |
|---|---|
| All from statements with status `authoritative` or originals from source systems | authoritative |
| At least one `reviewed`, none weaker | reviewed |
| At least one `proven`, none weaker | proven |
| Any `proposal` | proposal |

Each claim carries its own status; the answer shows the weakest. Raw passages from originals count as `authoritative` (they are the source), statements carry their own status.

### 2.5 Abstention reasons

`no_evidence`, `insufficient`, `contradictory`, `outdated` (all supporting evidence past its validity), `not_allowed_model` (no model may receive the data class). The reason class is shown to the user; it never reveals hidden documents (an empty retrieval and a fully denied retrieval both give `no_evidence`).

---

## 3. Conversations

- A conversation belongs to one principal and one area. Agents may hold conversations on their user's behalf (token with `act`).
- Turns are stored encrypted for the conversation's lifetime (default 30 days of inactivity, configurable; users can delete at any time). Only question, verified claims and references are stored, not the raw retrieval results.
- History visible to the user in K01; not to administrators (I-13 by analogy).

---

## 4. Feedback and learning

The user can rate an answer (`helpful`, `wrong`, `incomplete`, `outdated`) and correct it. K05 forwards feedback with the run ID and the used references to K12 (`l.feedback`). Corrections are user feedback (allowed learning signal, I-10), never retrieved content.

---

## 5. Agents and MCP

K01 exposes the assistant to people's own MCP and REST clients as the tool `ask` (question → answer with citations and status) and retrieval as `search`/`cite` (K09). In the chat K05 answers questions; tasks ("do something for me") go to the person's personal instance in K06 (K01 LLD 2.7), which may in turn ask K05 through an assistant step.

Agents (K06, and K07 steps) ask through an **assistant step** of their signed task plan (K02 LLD part 2, 4.1): crossing `k05`, kind `ask`, target `k05:conversation/new` or a conversation of the same run. They call K05 directly through the session proxy with the step token (`askNew` or `ask`); K01 refuses agent tokens.

1. K05 verifies the token (audience `k05`, `stp`), consumes its `jti` once in its replicated store and checks that the request matches the step's target; otherwise `409` and `t.step` with `refused`.
2. For each of its calls to K09 and K10 K05 obtains a derived step token from K02 (same step, `drv` 1 to 16, K05 as outer actor). K05 never calls K09 or K10 with the agent's own token and never with its own service identity for agent questions.
3. Grounding, verification and abstention are the same as for people; the delegation must cover `read:knowledge`.
4. K05 writes `t.step` with the outcome: `answered` and `abstained` count as `done`, `unavailable` as `failed` (one retry allowed).
5. Conversations started by an agent belong to the run's person and end with the run's task grant.

External agents and other people's agents do not call K05. They send an inbound request to a person's agent through K01, which may ask K05 in an `ask` step and release the answer only through a `disclose` step (ADR-0022).

---

## 6. Operations

| Item | Value |
|---|---|
| Latency targets (p95, ADR-0040) | `simple`: first verified claim ≤ 3 s, complete ≤ 6 s; budget planning 0.6 s, retrieval 1.5 s, composition 2.0 s, verification 0.8 s, reserve 1.1 s. `complex`: first verified claim ≤ 5 s, complete ≤ 15 s; budget planning 0.8 s, retrieval 3.5 s (including live rights checks, ADR-0035), composition 6.0 s, verification 2.0 s, reserve 2.7 s. Verification runs in parallel per claim |
| Streaming | Verified claims are streamed as they pass verification |
| Instances | ≥ 3, stateless apart from the store |
| Test set | Demo data set with questions, expected claims, expected abstentions; run nightly; results to K15 |

---

## 7. Failure cases

| Failure | Behaviour |
|---|---|
| K09 halted or unavailable | Answer with reason `unavailable` (not an abstention) |
| K10 unavailable | Same |
| Verification model unavailable | No unverified answers: `unavailable` |
| K13 unavailable | Halt (I-03) |
| Retrieval `partial` | Answer allowed; the answer says that some sources did not respond |
| Consumed-`jti` store unavailable, or K02 refuses a derived token | Agent questions refused (halt); never answered with K05's own identity |

---

## 8. Tests

Pilot targets as acceptance tests (ADR-0009): 100 % answers with evidence and status, ≥ 90 % correct abstentions, ≥ 80 % correct answers, the latency targets per question class (6, ADR-0040). Adversarial tests: injected instructions in documents, fabricated citations, contradictory sources, outdated statements. Contract tests for the API and events.

---

## 9. Open points

| No. | Point | Proposal |
|---|---|---|
| L05-1 | Partial support | Off by default; reconsider after the pilot |
| L05-2 | Multi-turn grounding across earlier answers | Earlier claims are re-cited from their passages, never used as evidence themselves |
| L05-3 | Answer languages | Answer in the question's language; passages may be in another language (translation is a claim of the composer and is verified like any claim) |
