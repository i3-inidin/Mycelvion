# K05 Assistant: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.3 (what a person wants to be remembered; interfaces to K03, K17 and K18) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K05, 3.1 (F3, F6), 4.1, 7.1, I-01, I-03, I-07, I-10, I-13; [ADR-0009](../../decisions/ADR-0009.md), [ADR-0012](../../decisions/ADR-0012.md); [K09 LLD](../K09-knowledge-layer/lld.md), [K10 LLD](../K10-model-gateway/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K05 answers people's questions **only from approved evidence**. Every answer names its sources and their status; when evidence is missing, or when contradicting sources rank the same, the assistant abstains instead of guessing. When one contradicting source clearly ranks higher, it answers from that source and names the differing one.

## 2. Responsibility

- Conversations for people (web, Teams) and agents (MCP, REST) arriving through K01.
- Planning a question: rephrasing for retrieval, task type, data class.
- Retrieval through K09 and generation through K10, nothing else (I-02).
- **Grounding:** every statement in the answer cites at least one passage; citations are verified before the answer is released.
- **Status** of the answer from the status of the evidence used (authoritative, reviewed, proven, proposal).
- **Abstention** when evidence is missing or insufficient, or contradicts at the same rank, with a short reason class.
- **Ranking of contradictions** before abstaining (LLD 2.3), so that old drafts next to current rules do not silence the assistant.
- Personal memory and preferences from K12 (only the user's own, I-13). What the person wants to be remembered, as they say in a question, goes there too.
- Feedback to K12 (L1 record).

## 3. Boundaries

- No actions on external systems (K11, stage 2) and no tool execution.
- No learning from content read (I-10); K05 records the run only through K12's interfaces.
- No decisions on access (K03) or routing (K10).

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Conversations, questions (streaming), answers, feedback | `k05.assistant.v1` (OpenAPI) |
| Provided | Conversations of a person who asked for access to their data, for K17 | `k05.assistant.v1` |
| Provided | Events: answer delivered, abstained, feedback, step token refused | `k05.events.v1` (AsyncAPI) |
| Used | Retrieval, passages | `k09.retrieval.v1` |
| Used | Generation | `k10.model.v1` |
| Used | Deletions, to take out what rests on them (I-09) | `k09.retrieval.v1`, `k09.events.v1` |
| Used | Personal memory (read, and what the person wants to be remembered), run records, feedback | `k12.experience.v1` |
| Used | Data classes | `k03.catalogues.v1` |
| Used | Requests about personal data, legal holds | `k17.events.v1`, `k17.privacy.v1` |
| Used | Data keys of the conversations | `k18.key-service.v1` |
| Used | Evidence | `k13.evidence.v1` |
| Used | Halt | `k14.halt.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K05-D1 | **Own orchestrator in Go**, no agent framework in the hot path | The flow is fixed and must be evidenced step by step; frameworks add hidden calls |
| K05-D2 | **Structured answers:** the model returns claims with passage IDs (JSON schema); the text is assembled from verified claims | Makes "100 % answers with evidence" (ADR-0009) checkable |
| K05-D3 | **Two-stage verification:** citation exists and was released to this run; then a support check per claim by a second model call | Catches invented and misattributed citations |
| K05-D4 | **Answer status = weakest status of the evidence that carries a claim** | Conservative; a proposal never looks reviewed |
| K05-D5 | **Abstention rules are explicit** (no evidence, low support, contradiction, outdated) with reason classes | Measurable abstention target ≥ 90 % |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Hallucinated content passes | Claim-level verification; claims without support are dropped; if too much is dropped, abstain |
| Prompt injection from documents | Evidence only in the untrusted `context` channel of K10; instructions inside evidence are ignored by the prompt contract and by verification |
| Latency above the targets per question class (p95, ADR-0040) | Parallel retrieval, streaming of verified claims, small model for verification |
| Over-abstention | Thresholds tuned on the test set per area; measured in K15 |
