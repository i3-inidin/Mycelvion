# K10 Model gateway: low-level design

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.4 (speech for the phone agent, 2.1, [ADR-0029](../../decisions/ADR-0029.md); step tokens, assistant steps, [ADR-0020](../../decisions/ADR-0020.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k10-model.openapi.yaml`](../../../contracts/k10-model.openapi.yaml), [`k10-events.asyncapi.yaml`](../../../contracts/k10-events.asyncapi.yaml); evidence type `f.model` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  C[K05, K06, K09, K12, k01-voice] -- k10.model.v1 --> G[Gateway<br/>Go, ≥ 3 instances]
  G --> RT[Router]
  RT --> K03[K03 model.use]
  RT --> K04[K04 admission]
  RT --> K16[K16 reserve / commit]
  G --> M[Masking<br/>Presidio recognisers]
  G --> A[Provider adapters]
  A --> P1[Commercial APIs]
  A --> P2[Local models<br/>vLLM, OpenAI-compatible]
  G --> K13[K13 f.model]
  Q[Quality runner] --> G
  CAT[(Catalogue, rules, scores<br/>PostgreSQL)] --> RT
```

| Building block | Task | Technology |
|---|---|---|
| Gateway | Internal API, streaming, context checks, evidence | Go |
| Router | Filter and score candidates (section 3) | Go, in process |
| Masking | Detect and pseudonymise personal data, restore in answers | Microsoft Presidio analyzer (MIT) as a sidecar service; own recognisers per area |
| Provider adapters | Map the internal API to provider APIs | Go; families: OpenAI-compatible (also Azure OpenAI, Mistral, vLLM, Ollama), Anthropic Messages, Google Gemini, AWS Bedrock |
| Quality runner | Runs test sets per task type against each admitted model | Go job, weekly and on new model versions |
| Catalogue | Providers, models, capabilities, prices, locations, scores, routing rules | PostgreSQL |

**Language (ADR-0001):** Go, consistent with the other crossings. Provider SDKs are not used in the hot path; adapters speak HTTP directly to keep streaming and timeouts under control.

---

## 2. Internal API

`k10.model.v1` is provider-neutral and close to the widely used chat format, so callers do not depend on one vendor:

| Operation | Purpose |
|---|---|
| `POST /v1/generations` | Text and multimodal generation, optional tool definitions, optional streaming (Server-Sent Events) |
| `POST /v1/embeddings` | Embeddings for K09 |
| `POST /v1/rerankings` | Reranking for K09 |
| `POST /v1/transcriptions` | Speech to text for one caller turn (2.1) |
| `POST /v1/speech` | Text to speech for one sentence, streamed (2.1) |
| `GET /v1/models` | Models the caller may use for a data class (filtered view) |
| Admin | Providers, models, routing rules, quality results |

Every request names a **task type** (`answer`, `summarise`, `extract`, `classify`, `code`, `reasoning`, `image`, `research`, `embed`, `rerank`, `transcribe`, `speak`), the **data class** of its inputs (the highest, from K09's evidence or the caller's own classification), and optionally a **routing hint** (`best`, `cheapest`, `fixed:<model>`). Evidence passages are sent in a separate `context` array marked as untrusted, never mixed into the instructions.

### 2.1 Speech (stage 4, ADR-0029)

`transcribe` and `speak` serve only the phone agent (K01 LLD part 3, 8). K10 accepts them only from the SPIFFE ID of `k01-voice`, without an access token, with purpose `customer-service`, the conversation's run and the header `Mycelvion-Requester` (the `x-` pseudonym, for evidence only). Phase 1 of the routing runs unchanged with principal `Service::"k01-voice"`, the call's data class (default `confidential`) and a model capability `speech-in` or `speech-out`; there is no step token and no `t.step`, because no agent calls.

- **No masking for audio.** Audio cannot be pseudonymised, and a spoken answer with placeholders is useless. Only models cleared for the call's data class are candidates; if none is healthy, the call fails with `k10.forbidden.no_model` and K01 hands the caller to a person. There is no masked fallback (section 4).
- **Latency.** Speech models are scored by quality and p95 latency; `best` takes latency into account for these two task types, because a caller waits. Timeouts: 3 s for a turn of up to 15 s audio, first audio of `speak` within 800 ms.
- **Cost.** Prices per audio second (`transcribe`) and per 1,000 characters (`speak`); reserved and committed in K16 against the line's cost cap like token costs.
- **Evidence.** `f.model` per call with `audio_seconds` or `characters`, the hash of the audio or text in and of the result out; no content is stored.
- **Voices.** `speak` uses synthetic voices from the catalogue only; a clone of a real person's voice is not admitted.
- The telephony provider's own speech engine may be registered as a provider like any other (location, contract flags, data classes) and then competes under the same rules.

---

## 3. Routing

### 3.1 Phase 1: filter (hard limits)

For each model in the catalogue:

1. Admitted in K04 for this area (cached ≤ 60 s).
2. K03 `model.use` with the call's data class, principal, agent and purpose → allow (batched over all candidates in one `DecideBatch`).
3. Capability matches the task type; context window ≥ estimated input + maximum output.
4. Provider healthy (circuit closed or half-open).
5. Routing rules of area, group and user: allow-lists and deny-lists of models or providers.

If no model remains, the call fails with `k10.forbidden.no_model` (uniform; reason in evidence).

### 3.2 Phase 2: score

Among the remaining candidates:

- `fixed:<model>`: that model if it passed phase 1, else error (no silent substitution).
- `best`: highest quality score for the task type; ties by cost.
- `cheapest`: lowest estimated cost among models whose quality score is at least the area's floor for the task type.
- Default per task type is configurable per area (e.g. `answer` → best, `classify` → cheapest).

Estimated cost = input tokens × input price + maximum output tokens × output price. Latency (p95 of the last hour) breaks remaining ties.

### 3.3 Budget and fallback

0. **Step token** (agent calls, ADR-0020): verify the token (audience `k10`, `stp`), consume its `jti` once in the replicated store, and check that the call's task type, model route and data class match the plan step; a mismatch ends the call with `k10.forbidden.step` and writes `t.step` with `refused`. Derived tokens of an assistant step (`stp.drv`, K05 as outer actor) are consumed the same way, charged to the step's K16 reservation, and get no `t.step` of their own; K05 writes it (K02 LLD part 2, 4.1).
1. Reserve the estimated cost in K16 for all applicable budgets. If refused, try the next cheaper candidate that meets the quality floor; if none, fail with `k10.forbidden.budget`.
2. Call the provider. On error (timeout, 5xx, rate limit) the circuit breaker counts the failure and the router takes the next candidate from the phase 2 order (fallback), re-reserving if needed. At most 2 fallbacks per call.
3. Commit the actual cost to K16; release the rest.
4. Write `f.model` to K13 (model, provider, data class, routing rule, tokens, cost), and for agent calls `t.step` with result and actual duration, before returning the final part of the answer. For streaming, the evidence entry is written when the stream ends; if K13 fails then, the stream ends with an error event and the caller must discard the answer (I-03).

---

## 4. Masking

| Data class of the call | Provider allowed for | Behaviour |
|---|---|---|
| any | `restricted` and above (e.g. local models, contractually bound EU providers) | No masking |
| `confidential` or lower | Only lower classes | Mask persons, e-mail, phone, IBAN, addresses, IDs before the call; restore in the answer |
| `personal-special` | Only local models | Never leaves the installation (K03 baseline + catalogue) |

Speech (`transcribe`, `speak`) is never masked: only models cleared for the call's data class are candidates (2.1).

Masking replaces each detected value with a stable placeholder per call (`<PERSON_1>`), keeps the mapping only in memory for the call, and restores placeholders in the answer. Detection: Presidio recognisers for German and English plus area-specific patterns (customer numbers). Measured on a labelled test set; recall target ≥ 95 % for names and IDs. If masking is required and the masking service is down, the call is refused (no unmasked fallback).

---

## 5. Catalogue and quality

| Entity | Fields |
|---|---|
| `provider` | id, family, endpoint, location (`eu`, `eea`, `adequate`, `other`, `local`), contract flags (no training, data retention), credential ref (K18), egress host list; families include speech APIs (stage 4) |
| `model` | id, provider, version, capabilities (including `speech-in`, `speech-out`, languages), context window, prices (input, output, per image, per audio second, per 1,000 characters), data classes allowed (proposal; K03 policy decides), state |
| `routing_rule` | area, group or user, task type, mode, allow and deny lists, quality floor |
| `quality_score` | model, task type, test set version, score, measured at |

Test sets per task type are versioned in the repository (demo data set, ADR-0009). A new model version starts with no score and is used only for `fixed:` calls until it has been measured.

---

## 6. Operations

| Item | Value |
|---|---|
| Instances | ≥ 3, stateless; HPA on concurrent streams |
| Overhead target | p95 ≤ 50 ms added latency without masking, ≤ 150 ms with masking (excluding the provider) |
| Timeouts | Per task type; first token ≤ 20 s, total ≤ 120 s (`research` longer) |
| Egress | Only K10 pods may reach provider hosts (network policy plus egress proxy allow-list) |
| Secrets | Provider keys in K18, rotated per provider policy |
| Local models | vLLM (Apache-2.0) with OpenAI-compatible API on GPU nodes; optional |

---

## 7. Failure cases

| Failure | Behaviour |
|---|---|
| K03 unreachable | Halt (503); never route without the data class decision |
| K16 unreachable | Halt for budgeted calls; configurable grace (default 0) |
| K13 unreachable | Halt (I-03) |
| Provider down | Circuit breaker, fallback within the allowed set |
| All candidates down | `k10.unavailable.providers`, retryable |
| Masking service down | Calls that need masking are refused |

---

## 8. Security

- No prompts or answers in logs; evidence holds hashes only.
- Provider credentials never leave K10; callers cannot pass their own keys. Agents hold approvals only, never a provider key (I-22).
- Tool calls proposed by models are returned to the caller as proposals; K10 never executes tools (that is K11).
- Response size and token limits per call protect budgets and downstream components.

---

## 9. Tests

| Level | Content |
|---|---|
| Routing | Every data class against every provider location: a disallowed combination never reaches the adapter |
| Masking | Labelled test set, recall and precision per entity type; round trip restoration |
| Budget | Reservation refused → cheaper candidate or error; no overspend under concurrency |
| Fallback | Simulated provider errors, circuit breaker states |
| Contract | OpenAPI against implementation; adapters against recorded provider responses |
| Quality | Test sets per task type produce scores used by routing |

---

## 10. Open points

| No. | Point | Proposal |
|---|---|---|
| L10-1 | Task classification when the caller does not know the task type | Caller must set it in stage 1; optional small local classifier later |
| L10-2 | Provider contract flags (no training, retention) as policy input | Add as Cedar attributes of `Model` in the next schema version |
| L10-3 | Caching of identical requests | Not in stage 1 (privacy and data class complexity) |
