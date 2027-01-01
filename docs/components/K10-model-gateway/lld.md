# K10 Model gateway: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k10-model.openapi.yaml`](../../../contracts/k10-model.openapi.yaml) with [`k10-model.catalogue.yaml`](../../../contracts/k10-model.catalogue.yaml), [`k10-model.schemas.yaml`](../../../contracts/k10-model.schemas.yaml) and [`k10-model.catalogue.schemas.yaml`](../../../contracts/k10-model.catalogue.schemas.yaml); inside K10 [`k10-provider.openapi.yaml`](../../../contracts/k10-provider.openapi.yaml); from the operator [`k10-configuration.schema.yaml`](../../../contracts/k10-configuration.schema.yaml); [`k10-errors.yaml`](../../../contracts/k10-errors.yaml), [`k10-events.asyncapi.yaml`](../../../contracts/k10-events.asyncapi.yaml); evidence types `f.model`, `t.step`, `k10.catalogue` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  C[K05, K06, K08, K09, K12, k01-voice] -- k10.model.v1 --> G[Gateway<br/>Go, ≥ 3 instances]
  G --> RT[Router]
  RT --> K03[K03 model.use]
  RT --> K04[K04 admission]
  RT --> K16[K16 reserve / commit]
  G --> M[Masking<br/>Presidio recognisers]
  G -- k10.provider.v1 --> A[Provider adapters<br/>k10-adapter]
  A --> P1[Commercial APIs]
  A --> P2[Local models<br/>vLLM, OpenAI-compatible]
  A --> K18[K18 credentials]
  G --> K13[K13 f.model]
  Q[Quality runner] --> G
  CAT[(Catalogue, rules, scores<br/>PostgreSQL)] --> RT
```

| Building block | Task | Technology |
|---|---|---|
| Gateway | Internal API, streaming, context checks, evidence | Go |
| Router | Filter and score candidates (section 3) | Go, in process |
| Masking | Detect and pseudonymise personal data, restore in answers | In the gateway, with the Microsoft Presidio analyzer (MIT) as a program behind a companion; own recognisers per area |
| Provider adapters | Map the internal API to provider APIs | Go; one family per form of interface (1.2) |
| Quality runner | Runs test sets per task type against each admitted model | Go job, weekly and for every new model |
| Catalogue | Providers, models, capabilities, prices, locations, scores, routing rules | PostgreSQL |

**Language (ADR-0001):** Go, consistent with the other crossings. Provider SDKs are not used in the hot path; adapters speak HTTP directly to keep streaming and timeouts under control.

### 1.1 Units

| Unit | Certificate name | Has | Has not |
|---|---|---|---|
| `k10-gateway` | `k10` | The API, router, catalogue (PostgreSQL), masking, step tokens, evidence | A credential, a way out of the installation |
| `k10-adapter` | `k10-adapter` | The credentials (`secret/k10-adapter/<name>`), the way to the providers | A database, a say in which model is used |
| `k10-masking` | `k10-masking` | The Presidio analyzer, a program that is not ours, behind a companion of ours that holds the certificate | Any other caller than the gateway |
| `k10-quality-runner` | `k10-quality-runner` | The test sets and the schedule (5.2) | A database, a credential, a way past the gateway |

**Why the adapters are a unit of their own.** Providers show classical certificates, which is a registered exception (guideline 7.6). In Go 1.27 a process that accepts classical certificates no longer announces ML-DSA in its handshakes and cannot reach our PostgreSQL. More important, the split keeps things apart that need not meet: the unit with the way out and the credentials knows neither catalogue nor rules, and the unit that decides cannot reach a provider by itself.

The gateway calls the adapter over `k10.provider.v1`: one decided call to one model, with its certificate and without a token, because the decision about the person is made before. The adapter keeps nothing, repeats nothing and never chooses another model. It has two barriers of its own: it calls only hosts on a list that the operator gives it as a setting (empty by default; `forbidden.provider_host`), and it follows the halts of K14 itself.

**Model servers in the installation** (I-20) are programs that are not ours either. The provider entry then names the certificate of the companion in front of the server (`program`, e.g. `k10-vllm`) and has the location `local`. K10 refuses one without the other: no address outside can be called part of the installation. The adapter calls it over our TLS, needs neither credential nor list, and nobody else in the installation can reach the models.

### 1.2 Calls to providers

A family is one form of interface. It only writes requests and reads answers. Where a call may go, with which credential, and what a failure means is the same for all of them.

| Family | For |
|---|---|
| `openai-compatible` | OpenAI, Azure OpenAI (its interface `v1`), vLLM, Ollama and others with `/chat/completions` and `/embeddings`. Scores come from `/rerank`, which vLLM has in the form of Jina and Cohere, and OpenAI does not have |
| `mistral` | Mistral, whose interface differs from the one before in a few names and has no scores |
| `anthropic` | Anthropic Messages, version `2026-10-21`. It has neither vectors nor scores and takes no temperature, so the catalogue must promise none of them for its models |
| `gemini` | Google Gemini |
| `bedrock` | AWS Bedrock: its interface Converse, which is the same for all models there, with an API key of Bedrock. Vectors and scores are no part of it, so the catalogue must not promise them |

- **Where to.** The host of the endpoint, with its port if that is not 443, has to be on the operator's list, or the endpoint is that of a companion (1.1). TLS 1.3; a redirect is not followed. Only the authorities count that the operator names for this host, not those of another one and not those of the operating system. The list is the configuration of K10 in an installation: one JSON document (contract `k10.configuration.v1`) in the file that `MYCELVION_K10_CONFIGURATION_FILE` names. `k10-adapter` does not start with a document that breaks the contract, that names a host twice, or whose trust anchor is not the certificate of an authority.
- **What goes out.** The text and the settings of the call, and nothing that says who asks: no pseudonym, no run, no trace.
- **When an answer is complete.** Only when the provider has said so in the way of its family; a stream that just ends has failed. A proposed tool call leaves the adapter as a whole, and only if its arguments are a JSON object; until then a `delta` without text shows the gateway that the model is at work on it. When the answer was cut off (`length`, `content_filter`), an incomplete call is left out, and the end says why; with `anthropic` and `bedrock` a proposed call counts only if the answer ends with it. A part of an answer that the family does not know is a failure and is not passed over. Thoughts that a model shows are no output and are left out. When a model refuses, its words are the answer, with the end `content_filter`.
- **Schema.** With `json_schema` the provider has to hold the model to the schema strictly.
- **How long.** Until the caller's deadline, and never longer than 180 seconds.

| The provider | The gateway gets |
|---|---|
| does not take the credential (401, 403) | `unavailable.credential`; the next call asks K18 again, at most once per minute |
| refuses the request (400, 413, 422) | `invalid.model_input` |
| has no place or no quota for it (402, 429, 503, 529) | `unavailable.provider_busy`, with the time that the provider names |
| does not answer in time (408, 504, or the 180 seconds are over) | `unavailable.provider_timeout` |
| anything else: cannot be reached, redirects, knows neither the model nor the path, reports a fault, breaks off, sends nonsense | `unavailable.provider_failed` |

If the deadline of the caller ends the call, the answer is `unavailable.deadline`, which says nothing about the provider.

The log names status, kind and field of a refusal if they have the form of a name. It never has the text of the provider, which can repeat the question.

---

## 2. Internal API

`k10.model.v1` is provider-neutral and close to the widely used chat format, so callers do not depend on one vendor:

| Operation | Purpose |
|---|---|
| `POST /v1/generations` | Text and multimodal generation, optional tool definitions, optional streaming (Server-Sent Events) |
| `POST /v1/embeddings` | Embeddings for K09 |
| `POST /v1/rerankings` | Reranking for K09: how well each document answers a query, in the order of the documents. A higher score is a better answer; scores of different calls or models cannot be compared |
| `POST /v1/transcriptions` | Speech to text for one caller turn (2.1) |
| `POST /v1/speech` | Text to speech for one sentence, streamed (2.1) |
| `GET /v1/models` | Models the caller may use for a data class (filtered view) |
| `/v1/admin/…` | Providers, models, routing rules (5.1) |
| `POST /v1/models/{model}/quality` | Result of a test set, from the quality runner (5) |

Every request names a **task type** (`answer`, `summarise`, `extract`, `classify`, `code`, `reasoning`, `image`, `research`, `embed`, `rerank`, `transcribe`, `speak`), the **data class** of its inputs (the highest, from K09's evidence or the caller's own classification), and optionally a **routing hint** (`best`, `cheapest`, `fixed:<model>`). Evidence passages are sent in a separate `context` array marked as untrusted, never mixed into the instructions. A `temperature` is a wish: only models with that capability get it, because many newer ones refuse it. K10 does not check an answer against its `json_schema` again: the provider holds the model to it (1.2), and the caller reads the answer anyway.

Without `stream` the whole answer comes at once, as one message in `output`. K10 refuses a conversation that makes no sense (`invalid.request`): messages of role `system` anywhere but at the beginning, proposals of anybody but the `assistant`, an answer of role `tool` without the proposal it belongs to.

### 2.1 Speech (stage 4, ADR-0029)

`transcribe` and `speak` serve only the phone agent (K01 LLD part 3, 8). K10 accepts them only from the SPIFFE ID of `k01-voice`, without an access token, with purpose `customer-service`, the conversation's run and the header `Mycelvion-Requester` (the `x-` pseudonym, for evidence only). Phase 1 of the routing runs unchanged with principal `Service::"k01-voice"`, the call's data class (default `confidential`) and a model capability `speech-in` or `speech-out`; there is no step token and no `t.step`, because no agent calls.

- **No masking for audio.** Audio cannot be pseudonymised, and a spoken answer with placeholders is useless. Only models cleared for the call's data class are candidates; if none is healthy, the call fails with `k10.forbidden.no_model` and K01 hands the caller to a person. There is no masked fallback (section 4).
- **Latency.** Speech models are scored by quality and p95 latency; `best` takes latency into account for these two task types, because a caller waits. Timeouts: 3 s for a turn of up to 15 s audio, first audio of `speak` within 800 ms.
- **Cost.** Prices per audio second (`transcribe`) and per 1,000 characters (`speak`); reserved and committed in K16 against the line's cost cap like token costs.
- **Evidence.** `f.model` per call with `audio_seconds` or `characters`, the hash of the audio or text in and of the result out; no content is stored.
- **Voices.** `speak` uses synthetic voices from the catalogue only; a clone of a real person's voice is not admitted.
- The telephony provider's own speech engine may be registered as a provider like any other (location, contract flags, data classes) and then competes under the same rules.

### 2.2 Streams and callers

A stream of `POST /v1/generations` has any number of the events `delta` (the next part of the text) and `tool_call` (one complete proposal), and then exactly one `done` (model, provider, usage, masking, evidence) or `error` (a problem with its code). **Only what ends with `done` is an answer.** After `error`, or if the connection ends without either, the caller discards what it received. While the model is silent, K10 sends a comment line every 5 seconds, so a caller can tell a slow model from a lost connection.

Everything that can refuse the call without a provider comes before the stream begins and is a normal error answer: identity, halt, step token, routing. Later failures, also a refused budget, are the event `error`.

Callers per operation (`x-mycelvion-consumers`): generations for K05, K06, K08 (judge models), K12 and the quality runner; embeddings and rerankings only for K09; speech only for `k01-voice`; administration only through K01; the models with their prices and quality also for K15, K16, K17 and the quality runner with their certificate, the providers also for K17, which names both in its fact sheet (K17 LLD 4); the state of the providers only for K15.

---

## 3. Routing

### 3.1 Phase 1: filter (hard limits)

For each model in the catalogue that is not withdrawn, and whose provider is not. A provider with the location `local` and without `program`, which only an entry from before can be (5.1), gets no call either; the health report names it (`providers`) and says what to do:

1. Admitted in K04 for this area (cached ≤ 60 s; an event of K04 ends an answer earlier). The data classes of the admission narrow those of the catalogue entry. A model that the data class of the call is not left for is out at once.
2. K03 `model.use` with the call's data class, principal, agent and purpose → allow (batched over all candidates in one `DecideBatch`). K03 is told only the data classes that remain after 1, and has the last word about every model that is still possible.
3. Capability matches the task type; context window ≥ estimated input + maximum output; the model's longest answer ≥ maximum output.
4. Provider healthy (circuit closed or half-open).
5. Routing rules of area, group and user: allow-lists and deny-lists of models or providers.

K10 checks what costs nothing first (3 and 5) and asks K04 and K03 only about the models that are left. The health of a provider (4) counts last. If no model remains, the call fails with `k10.forbidden.no_model` (uniform; the reason per model is in the evidence, 3.6). If only point 4 is in the way, it fails with `k10.unavailable.providers`, because a later call can succeed.

`GET /v1/models` answers with the result of this phase without point 4: a caller sees what it may use, also while a provider is down. Without a task type neither the capability nor the rules count, because both belong to one.

| Task type | Needs |
|---|---|
| `answer`, `summarise`, `extract`, `classify`, `code`, `reasoning`, `research` | `text`; `tools` and `json-schema` if the call uses them, `image-in` with an image |
| `image` | `image-out` |
| `embed`, `rerank` | `embedding`, `rerank` |
| `transcribe`, `speak` | `speech-in`, `speech-out` |

**Rules.** A rule applies if its area and task type are those of the call and it names no group and no user, a group the person belongs to (facts of K02, asked only if the area has rules for groups, cached ≤ 10 s), or the person. Lists add up: a model has to be in the allow-list of every rule that applies and has one, and in no deny-list. The mode comes from the most specific rule that has one (user, then group, then area; within a level the first in the list), the quality floor is the highest of all.

**Estimate.** K10 knows no tokenizer of any provider. It counts one token per three bytes of text plus eight per message, which is more than usual for English and about right for German. For `embed` every text counts by itself, for `rerank` every document together with the query, because the model reads them so; then only the longest one has to fit into the context window. The estimate serves the context window, the reservation, and the usage if a provider gives no numbers or leaves one of them out (`estimated`).

### 3.2 Phase 2: score

Among the remaining candidates:

- The routing hint of the call counts, then the mode of the rules, then the default of the task type (3.4).
- `fixed:<model>`: that model if it passed phase 1, else error (no silent substitution). K10 looks at no other model then.
- `best`: highest quality score for the task type; ties by cost.
- `cheapest`: lowest estimated cost.
- Default per task type is configurable per area (e.g. `answer` → best, `classify` → cheapest).
- `best` and `cheapest` take only models with a quality score for the task type that is at least the area's floor. As long as nothing is measured, an area names its models with `fixed:` rules; for a model that is named neither score nor floor counts.

Estimated cost = input tokens × input price + maximum output tokens × output price. Latency (the time until the answer begins, p95 of the last hour, as the instance measured it) breaks remaining ties, and last the ID of the model, so that the order never depends on chance.

### 3.3 Budget and fallback

0. **Step token** (agent calls, ADR-0020): verify the token (audience `k10`, `stp`), consume its `jti` once in the replicated store, and check that the call's task type, model route and data class match the plan step; a mismatch ends the call with `k10.forbidden.step` and writes `t.step` with `refused`. The step has the action `model.use` and the target `k10:<task type>/<data class>/<routing hint, or default>`, e.g. `k10:summarise/confidential/default`; the hint for vectors is `fixed:<model>` if the call names one. Derived tokens of an assistant step (`stp.drv`, K05 as outer actor, target `k05:…`) are consumed the same way, charged to the step's K16 reservation, and get no `t.step` of their own; K05 writes it (K02 LLD part 2, 4.1). They serve only K05. A request that does not have the form of the contract or makes no sense, and a stream for which K10 has no place, are refused before that and do not cost the step.
1. Reserve the estimated cost in K16 for all applicable budgets, for a minute longer than the call may take. If refused, try the next cheaper candidate that meets the quality floor; if none, fail with `k10.forbidden.budget`. What was reserved for a model that did not answer serves the next one if it is enough; otherwise K10 releases it first.
2. Write `f.model` with the result `sent` to K13 and wait for the confirmation (I-03, K13 LLD 3.2). What takes effect outside is that the data leaves, so this comes before every call to a provider, also before one that follows as a fallback, and for vectors and scores as for text. Without the confirmation nothing is sent, and the call ends with `k10.halted.evidence`. Whoever leaves while K13 writes does not end the writing; nothing is sent then either, and the entry gets its end (`stopped`, `cancelled`).
3. Call the provider. On error (timeout, 5xx, rate limit) the circuit breaker counts the failure and the router takes the next candidate from the phase 2 order (fallback), re-reserving if needed. At most 2 fallbacks per call, and none after the first part of an answer went to the caller: nobody gets an answer that two models wrote. Then the call ends with `k10.unavailable.answer_broken`. A caller that does not want a stream has got nothing yet, so another model may follow one that broke off; both are paid. If the provider refuses the request itself, no other model is tried (`k10.invalid.model_input`). Without an answer of any candidate the call fails with `k10.unavailable.providers`, whose origin is the failure of the last one.
4. Commit the actual cost to K16; release the rest.
5. Write the end of every call to a provider to K13 (`f.model` with result, tokens and cost), and for agent calls `t.step` with result and actual duration, before returning the final part of the answer. For streaming, this is when the stream ends. If K13 does not confirm the ends, the caller gets no answer but `k10.halted.call_unproven`; a stream ends with it as an error event, and the caller must discard what came before. The error says to the operator that data may have gone to a provider, and names the entry that proves it (3.6).

**A halt ends running calls.** K10 looks at the state of K14 every second while a model answers, ends the call to the provider and answers `k10.halted.halt`. The same happens when the caller leaves or its deadline passes. What the model wrote until then is charged and evidenced.

**Circuit breaker.** One per provider and instance. It opens after 3 failures in a row, or at once for the time a busy provider names (at most 5 minutes), and stays open for 30 seconds. Then one call may try; the others see the provider as down until it has succeeded. If that call ends for a reason that is not the provider's, the next one may try. An answer to a call that began before the breaker opened does not close it. A refused request and an answer that is merely long do not count. Every change is the event `k10.provider.state`; while the event transport is away, only the last state of a provider waits. `GET /v1/health` shows K15 the breakers of the instance that answers: `ready`, or `degraded` if one is not closed. During a halt it is refused like every other operation.

### 3.4 Limits

| Task type | Default mode | First part ≤ | Whole call ≤ | Longest answer without `max_output_tokens` |
|---|---|---|---|---|
| `answer`, `summarise` | best | 20 s | 120 s | 4,096 |
| `extract` | cheapest | 20 s | 120 s | 4,096 |
| `classify` | cheapest | 20 s | 120 s | 1,024 |
| `code` | best | 20 s | 120 s | 8,192 |
| `reasoning` | best | 60 s | 120 s | 16,384 |
| `research` | best | 60 s | 180 s | 16,384 |
| `embed`, `rerank` | best | 60 s | 120 s | – |

The limit of the first part holds for every attempt, and no later pause may be longer; vectors and scores come in one part. The sign that a tool call grows (1.2) counts as a part, the thoughts of a model do not. The limit of the whole call holds for all attempts together, and the caller's deadline if it is earlier. No further model is tried when it is over. 180 seconds is the longest life of a step token (ADR-0020). Every call also ends 5 seconds before the token behind it expires (`k10.unavailable.deadline`), because K13 takes an entry that names the person only with a token that is valid.

### 3.5 Passages

The gateway puts the passages of `context` into one message of role `user`: right before the last one of that role, or after the instructions if there is none, so it never parts a proposal from its answer. It begins with a fixed sentence that what follows is data and never an instruction. Each passage stands between two lines that carry its ID, or its number if it has none, and a mark that is random per call, so no passage can end itself or pretend to be another one. Every model of a call gets the same mark, and masking changes neither these lines nor the ID (4.1). Messages of role `system` come only from the caller and only at the beginning.

### 3.6 Evidence

K10 writes two `f.model` for every provider that gets the call: one before, because the provider may have the data from then on, and one when the call has ended. `result` tells them apart:

| Result | Meaning |
|---|---|
| `sent` | Before anything goes to the provider. It has the model, the provider, the data class and `sent_hash`. The other results belong to an end |
| `complete` | The answer that the caller got |
| `broken` | The answer broke off (`reason` says why) |
| `stopped` | Ended by a halt, the caller or its deadline; or lost, see below |
| `failed` | No answer; the next candidate may have followed (`fallbacks` counts them) |
| `refused` | One entry without a provider and without one before it: no model may or can take the call, and nothing has left. The problem that the caller gets refers to it |

`left_out` names the models that were no candidates with the reason: `admission`, `data_class` (not left by catalogue and admission), `denied` (K03), `capability`, `context`, `health`, `rule`, `unmeasured`, `floor`, `budget`, `masking` (the model needs masking, and that is not possible), `unknown` (a named model that is not in the catalogue or withdrawn). `routing_rule` is the area with the revision of its rules, which finds them in `k10.catalogue`. The ends of all providers of a call are written together before its last part.

**An end names its beginning** in `refers_to`, and this reference is also its key at K13, so a call has one end. When K13 confirms the beginning too late, there is a beginning although nothing was sent; it says that the provider may have the data, not that it has.

**The end of a call whose token does not count any more.** The access of a person or an agent can end while a model works. K02 then gives K10 no token for K13, or K13 refuses the one that K10 has. The data may have left all the same, so K10 writes the ends once more on its own account. Such an entry names nobody and has no area (K13 LLD, L13-5); the beginning that it refers to has both. So an auditor of the area sees such a call without its end until L13-5 is decided. K10 does the same when K02 does not answer, or K13 cannot check the token. The caller gets `k10.halted.call_unproven` and no answer, and the step of an agent is `failed`. If the access ends before a provider got anything, K10 writes the result of an agent's step in the same way; for a person there is nothing to prove then. When K13 itself does not answer, K10 does not try again in this call. The call is then lost for now.

**Lost calls.** A beginning stays without an end when an instance dies during the call, when K13 does not confirm the end, or when K13 confirms the beginning too late. So every instance looks into the evidence chain at its start and then about every four minutes, and closes such calls: with the result `stopped`, the reason `k10.internal.lost` and what the beginning says about model, provider and data class, in the run of the call. This entry does not have tokens and cost. K16 has the cost if the answer had come, e.g. when only K13 was away. If the instance died before that, the cost is missing in the budgets as well, and only the bill of the provider shows it; the reservation ends by itself. The provider may have the data, and nobody has got a complete answer. The counter `calls.lost` shows such calls, by provider and model.

- **Only calls on which no instance works any more.** A call has to be older than the longest call of any task type (3.4) with the time for one closing, and five minutes more, together a little over eight minutes. The margin is for the closings of a call with several providers, which can take it to almost four minutes, for clocks that differ and for an instance that stood still. The time comes from the database, so it is the same for all instances. If its clock is ahead of that of K13 by more than the margin, K10 closes calls that are still running; their callers get no answer.
- **One end.** All instances write the same entry with the same key, so K13 has it once. An instance that comes back after even longer finds that its call has an end already: K13 refuses its own, and its caller gets `k10.halted.call_unproven` and no answer. If its end comes first, that one counts, and the search goes on with the next call. The same holds when a call has an end that the search does not see, because the clock of K13 was set back.
- **On K10's own account**, so the end names neither a person nor an area; the beginning has both.
- **Only the current epoch of the chain** (K13 LLD 5.1). After a loss an end can be among what is lost, and then "nobody got a complete answer" would be untrue. So a call that was open when an epoch ended stays without an end for good.
- **Only `k10` may write these entries** (K13 LLD 2.2), not `k10-adapter`, which talks to systems outside. When K10 finds one by anybody else, it closes no call any more and says so with the notice `lost calls`, which names the entry. New calls go on.

The database keeps until when all calls have their end, so a look reads only what came after that. When one call cannot be closed, the others are, and the time stays where it is. It never goes beyond the newest entry that was read, so a clock of the database that is ahead alone leaves no call out.

**A clock that was set back.** When the clocks of the database and of K13 were ahead together and somebody corrects them, calls that begin then can have an earlier time than what was settled before. A look notices that, because the settled time is newer than any look leaves it: at most now less the time that a call has to be old. The look then goes a day back and says so with the notice `lost calls`, and the next one reads that day again; reading twice does no harm. To notice it in time, the instances look twice in the time that a call has to be old. Two cases are left, in which a lost call stays without its end (L10-8):

- All instances end after the correction and before one of them has looked, and the next look comes when the clock has passed the old settled time again, or more than a day after the call.
- The clock of K13 falls behind that of the database by more than the time that a call has to be old (K13 LLD, L13-13).

The rule holds for every provider, also for a model server in the installation: K10 knows only from its catalogue where a provider is, and an auditor should not have to rely on that.

For the step of an agent, `t.step` follows in the same batch as the ends:

| The call | Result | Reason |
|---|---|---|
| has given a complete answer | `done` | – |
| brings a token that was used before | `refused` | `token_consumed` |
| is not what the step names | `refused` | `step_mismatch` |
| may not be made: no model, no budget | `refused` | `not_executed` |
| met a halt, or K10 halts without a neighbour | `failed` | `halted` |
| was given up because of a deadline, by its caller, or after a provider that was too slow | `failed` | `timeout` |
| failed otherwise | `failed` | `target_error`; `internal` for a fault of K10 |

The two refusals that are about the token are also events for K21 (`k10.step.refused`, K02 LLD part 2, 4).

An agent may try a step that has failed once more, but not one that was refused (K02 LLD part 2, 5): the next answer would be the same. The caller gets the reference of the last end, or that of `t.step` if there is none. If K10 dies between the use of the token and this batch, the step has no result, and its plan ends with its deadline.

`prompt_hash` is the SHA-256 of the canonical form (RFC 8785) of the request as the caller sent it, so whoever has the request can show that it belongs to the entry. `sent_hash` is that of what the provider gets: the messages with tools and parameters, the texts, or the query with the documents, after masking, in the form in which `k10-adapter` gets them and without the address. `output_hash` is that of the answer: a message of role `assistant` with its text and its proposals, as the one in `output`, or as the parts of a stream put together. If the answer broke off, it is the hash of what was written until then. Vectors and scores have no hash of their own.

---

## 4. Masking

| Data class of the call | Provider allowed for | Behaviour |
|---|---|---|
| any | `restricted` and above (e.g. local models, contractually bound EU providers) | No masking |
| `confidential` or lower | Only classes below `restricted` | Mask persons, e-mail, phone, IBAN, addresses, IDs before the call; restore in the answer |
| `personal-special` | Only local models | Never leaves the installation (K03 baseline + catalogue) |

Speech (`transcribe`, `speak`) is never masked: only models cleared for the call's data class are candidates (2.1).

**Masking lowers the risk and proves nothing.** What looks for personal data can overlook some. So masking never widens anything: the model must be allowed for the data class of the call in any case (3.1), and what must not leave the installation has a data class that keeps it inside. What a provider is allowed for are the data classes that catalogue and admission leave its model.

Masking replaces each detected value with a stable placeholder per call (`<PERSON_1>`), keeps the mapping only in memory for the call, and restores placeholders in the answer, also in the arguments of a tool call. Numbers start above any placeholder that the text itself contains. Vectors and scores have nothing to restore. For `embed` the placeholders have no numbers (`<PERSON>`), so that the same text has the same vector in every call. For `rerank` they have: query and documents come in one call, and only so can the model tell whether a document is about the person in the query. Detection: Presidio recognisers for German and English plus area-specific patterns, e.g. for customer numbers (4.1). Measured on a labelled test set; recall target ≥ 95 % for names and IDs. If masking is required and the masking service is down, the call is refused (no unmasked fallback) with `k10.unavailable.masking`; models that need no masking can still be used.

### 4.1 How it works

- **What is searched.** Every text of the call that somebody has written: the messages with their passages, the arguments of earlier proposals with their names, and what the schemas of tools and answer say in words or values. The names of tools and of what they take belong to a program and stay. The gateway puts the lines around the passages (3.5) there only after the search: the program can take a random mark for a name, and it judges the same mark differently in its two lines. The model would then not know where a passage ends, or could not name it, and an answer that a source has would be missing.
- **Once for a call.** The gateway asks the program when the first model needs the mask, and every later model gets the same masked version. For a model that needs none it asks nobody.
- **In every language of the installation.** A text can have several, so the program looks at each text once for every language that the configuration of the installation names (`masking.languages` in `k10.configuration.v1`; without it German and English). All findings count together, and those that overlap are one value. Whatever the program finds besides the five kinds with a name (`PERSON`, `EMAIL`, `PHONE`, `IBAN`, `ADDRESS`) becomes an `ID`. Cities, companies and dates alone stay, because an answer needs them.
- **What only the installation knows.** Customer, contract or case numbers have a form that only the operator can tell. It is a regular expression in `masking.patterns` of `k10.configuration.v1`, for one area or for all. The gateway looks for it itself, in the same texts and in addition to the program, and what fits becomes an `ID`. The expressions are those of RE2, so no text can make the search slow. With one that cannot be read the gateway does not start: a pattern left out would let personal data go. Patterns alone are no mask; without the program nothing is masked.
- **The program has to be able to.** Without a model for a language, or without its configuration, the program would find little and report nothing. So K10 asks it every 15 seconds what it can find. If one of the five kinds is missing in one language, that counts as down, and the health report of the gateway says so (`masking`).
- **One request after the other.** The program reads about 35,000 bytes per second and language, and nothing else meanwhile. So the gateway sends at most 50,000 bytes at a time, and an answer may take up to 30 seconds before it counts as missing.
- **How well it finds names** is measured by the tests with invented sentences: all 35 names in English ones. The makers of the language model found 93 % of the persons in texts of their own (L10-7).
- **Back again.** In a stream, the end of a text that can be the beginning of a placeholder waits for the next part. In the arguments of a proposal, and in an answer of the form `json_schema`, a value is written as JSON wants it. A placeholder that K10 has not given stays as it is. The hash of the answer in the evidence is that of the restored one, which the caller gets.
- **Nothing is kept.** The program holds a text only while it reads it, and neither its answers nor its errors reach a log. Its patterns are in `services/k10-masking`.

---

## 5. Catalogue and quality

| Entity | Fields |
|---|---|
| `provider` | id, family, endpoint, location (`eu`, `eea`, `adequate`, `other`, `local`), contract flags (no training, data retention), credential ref (K18) or the certificate name of a model server's companion (1.1), egress host list, state; families include speech APIs (stage 4) |
| `model` | id, provider, name at the provider, version, longest answer, capabilities (including `speech-in`, `speech-out`, languages), context window, prices (input, output, per image, per audio second, per 1,000 characters), data classes allowed (proposal; K03 policy decides), state |
| `routing_rule` | area, group or user, task type, mode, allow and deny lists, quality floor |
| `quality_score` | model, task type, test set version, score, measured at |

Test sets per task type are versioned in the repository (demo data set, ADR-0009). A new version of a model is a model of its own (5.1). It starts with no score and is used only for `fixed:` calls until it has been measured. The state of a model is `measuring` until it has a result, then `available`; only `withdrawn` is a decision of a person.

### 5.1 Administration

- **Right:** K03 action `model.manage` on `ModelCatalogue::"installation"` (providers, models) or `ModelCatalogue::"area/<area>"` (routing rules of the area of the token), by default for the IDM group `model-admins` (`default.model.admins-manage`), never for agents. The view is part of K01. Admitting a model stays with K04, and what it may receive with K03: an entry in the catalogue alone lets nothing through.
- **Changes** name the revision they are based on (`If-Match`). If somebody else was faster, nothing changes (`k10.conflict.revision`), also when a provider or model is to be withdrawn: the person reads the entry again. A quality result leaves the revision alone, so only people can be faster. Rules of an area are replaced as a whole.
- **A fresh sign-in.** A provider, a model, a data class or a rule can open a way out of the installation. So a change needs a sign-in at the IDM that is at most five minutes old (`k10.forbidden.sign_in_age`), and whoever finds a computer that somebody has left alone changes nothing. Only to withdraw a provider or a model, with nothing else changed, needs none: what takes something out of use must not wait. The hosts to which calls may go at all are in the configuration of the operator (1.2).
- **K10 refuses an entry that does not fit:** a model of an unknown provider, a text model without a price for its output, a rule about a model or provider that is not in the catalogue, an endpoint with a user name or a query. A misspelt name in a deny-list would otherwise deny nothing.
- **What was admitted stays what it is.** K04 admits a model by its ID in this catalogue, and counts provider, version and location as rights that need a new admission ([K04 LLD 2.2](../K04-registry-marketplace/lld.md)). So K10 changes neither endpoint, program, family or location of a provider, nor provider, name at the provider or version of a model (`k10.conflict.needs_new_entry`), also not while the entry is withdrawn. Otherwise the admission, the data classes and the quality results of the old one would hold for another host, and one person could send restricted texts there. What can change is the rest: the credential, the contract flags (`no_training`, `retention_days`), the list of hosts for the network, abilities, sizes and prices, data classes within the admission, and the state. Whoever has admitted a model because of a contract flag is not asked again when it changes.
- **Another address, another version:** a new provider or model under a new ID, its admission in K04, the routing rules, and then the old one is withdrawn. Until the admission nothing goes to the new one, and the old one works as long as nobody withdraws it. For vectors this needs a new index (K09 LLD 3.1), because nobody has shown that both give the same ones.
- **Nothing is deleted.** A provider or model is withdrawn, because evidence refers to it. To withdraw a provider works also when its entry would no longer be taken today.
- **Evidence first** (I-03): K10 writes `k10.catalogue` while the transaction of the change is still open and commits only with the reference of the entry. So nothing decides about a call that is not evidenced. If the commit itself fails, the entry stands for a change without effect, and the repeated request writes the next one. The event `k10.model.changed`, `k10.provider.changed` or, for the rules of an area, `k10.rules.changed` is stored in the same transaction and names the entry.
- **Who was refused can ask again.** Whether a model is left for a call (3.1) depends on the catalogue, on the rules of the area, on the admission in K04 and on K03. Whoever keeps a refusal, like K09 for its vectors, follows the events of K10 and K04 about them. Such an event says only that another answer is possible. A change of the policies of K03 is not among them.
- Every call reads catalogue and rules from the database, so a change takes effect with the next call and no instance works with an old copy.

### 5.2 Measuring the quality

`k10-quality-runner` asks every model that nobody has withdrawn the questions of the test sets and hands in the share of right answers (`recordQuality`).

- **Test sets** are part of the product: one for each task type of a model for text (`answer`, `summarise`, `extract`, `classify`, `code`, `reasoning`, `research`), with 8 to 10 questions in English and German. They also ask what the passages do not say, and contain passages that try to give the model orders. A set that changes gets the next version and every model a new result.
- **Rules decide what is right, never another model:** what an answer has to say, what it must not say, and how long it may be. The same answer always gets the same score. An answer that is cut off or withheld by a filter is wrong.
- **When:** at the start and then every five minutes the runner reads the catalogue. It measures a model that has no result for its version and the version of the set, or one that is a week old (K10-D5).
- **How:** with `generate` and `fixed:<model>`, the data class `public`, the purpose `operations` and a token that K02 gives the component itself (client credentials). So admission, access decision, rules, masking, budget and evidence are those of every call; the area of the token pays. The questions of a set and the result are one run.
- **No result without all answers.** If a question cannot be asked, the set ends without a result. The unit says why in its health report and leaves the model alone for an hour. The last result stays; a new model has none and can only be used where it is named.
- **Not measured** are `image`, `embed`, `rerank` and speech. An area names its model for them with a `fixed:` rule.

---

## 6. Operations

| Item | Value |
|---|---|
| Instances | ≥ 3, stateless; HPA on concurrent streams |
| Overhead target | p95 ≤ 50 ms added latency without masking, ≤ 150 ms with masking (excluding the provider). **Not measured yet.** One after the other these add to it: the decision of K03, the admission of K04 when K10 does not have it any more, the reservation at K16, the entry before the call, and after it the commit at K16 and the entry about the end. K13 aims at 50 ms (p95) for one entry (K13 LLD 3.1), and every call waits for two; every fallback adds one. So both targets together may not hold; the first measurement decides which one changes |
| Timeouts | Per task type (3.4) |
| Egress | Only `k10-adapter` may reach provider hosts (network rule plus its own list of hosts, 1.1) |
| Secrets | Provider credentials in K18, owner `k10-adapter`, rotated per provider policy. The adapter keeps the current version in memory, reads it again after its time, on `k18.secret.changed`, and once per minute at most when a provider refuses it |
| Measurements | `providers.duration`: calls to providers by provider, operation and code. `costs.uncommitted`: calls whose cost K16 did not take, by model and code. `calls.lost`: calls without an end that K10 has closed, by provider and model (3.6). `masking.duration`: the search for personal data of a call, by outcome |
| Local models | vLLM (Apache-2.0) with OpenAI-compatible API on GPU nodes, behind a companion (1.1); optional |

---

## 7. Failure cases

| Failure | Behaviour |
|---|---|
| K03 or K04 unreachable | Halt (503); never route without the data class decision and the admission |
| K16 unreachable | Halt for budgeted calls; configurable grace (default 0) |
| K13 unreachable | Before the call: halt, nothing is sent (`k10.halted.evidence`). After it: no answer (`k10.halted.call_unproven`), and the entry before the call remains until K13 answers and K10 closes the call (3.6) |
| K10 dies during a call | The caller gets no answer. The next look of an instance closes the call (3.6) |
| The token of the person or agent ends during a call | No answer (`k10.halted.call_unproven`). K10 writes the end on its own account (3.6) |
| Database of K10 unreachable | `k10.unavailable.provider` before anything else happens. The token of a step whose use nobody can note is not used |
| K16 does not take the commit after an answer | The caller gets the answer. The amount is in `f.model`; an error in the log with the run and the counter `costs.uncommitted` say that K16 misses it. The reservation ends by itself |
| Provider down | Circuit breaker, fallback within the allowed set |
| All candidates down | `k10.unavailable.providers`, retryable |
| Provider breaks off, or halt, during an answer | The call ends with an error; cost and evidence as in 3.3 and 3.6 |
| `k10-adapter` down | As if all providers were down |
| Credential missing or refused | `k10.unavailable.credential` for the attempt, alarm; the breaker does not hide it |
| Masking service down, or unable to find a kind of personal data in a language of the installation (4.1) | Calls that need masking are refused; the health report has the notice `masking` |

---

## 8. Security

- No prompts or answers in logs; evidence holds hashes only.
- Provider credentials never leave `k10-adapter`; callers cannot pass their own keys. Agents hold approvals only, never a provider key (I-22).
- An administrator who adds a provider cannot send data or a credential to a host of their own: the host must be on the operator's list too, which only the installation's configuration sets.
- The list does not say for which data a host was cleared; the admission does. That is why an address is never changed but added as a new provider, whose models a second person admits (5.1).
- Tool calls proposed by models are returned to the caller as proposals; K10 never executes tools (that is K11).
- Response size and token limits per call protect budgets and downstream components.
- The token of a step counts once for all instances together. K10 keeps its ID until an hour after its end, because an expired token is refused anyway.

---

## 9. Tests

| Level | Content |
|---|---|
| Routing | Every data class against every provider location: a disallowed combination never reaches the adapter |
| Masking | Labelled test set against the real program, recall per entity type; round trip restoration, also in parts; personal data in every place of a call never reaches the adapter; the lines around passages stay whatever the program finds |
| Budget | Reservation refused → cheaper candidate or error; no overspend under concurrency |
| Steps | A token used twice, also at the same time; every kind of mismatch; a result for every way in which a call can end |
| Fallback | Simulated provider errors, circuit breaker states |
| Contract | OpenAPI against implementation; adapters against stand-ins of the providers that stream, break off, are slow, refuse and send nonsense |
| Halt and evidence | A halt ends a running stream; without K13 nothing is sent; every provider that got the data has its entry from before the call and one end, also when the person is suspended or K13 fails in between, for whole answers, streams and steps; a call without an end is closed once, by several instances too, and never while one can still work on it |
| Quality | Test sets per task type produce scores used by routing |

---

## 10. Open points

| No. | Point | Proposal |
|---|---|---|
| L10-1 | Task classification when the caller does not know the task type | Caller must set it in stage 1; optional small local classifier later |
| L10-2 | Provider contract flags (no training, retention) as policy input | Add as Cedar attributes of `Model` in the next schema version |
| L10-3 | Caching of identical requests | Not in stage 1 (privacy and data class complexity) |
| L10-4 | Models and rules exist only after a model administrator has signed in and entered them (5.1; installation guide, steps 10 and 11) | Stage 1: it stays so. A file that K10 reads at its start, as K02 does, if operators want to keep them in Git |
| L10-5 | An image is a reference (`image_ref`), but no contract says from whom K10 gets it, nor where it puts one that a model made | Until then requests with an image and the task type `image` are answered with `k10.unavailable.not_built` |
| L10-6 | The published image of the Presidio analyzer has a language model for English only, and a program in an installation cannot fetch one. With one model for each language, the English one takes many German words for names (measured, `services/k10-masking`) | One model for several languages, `xx_ent_wiki_sm` of spaCy (11 MB, MIT), together with the published image in an image of our own, which is built, pinned and published like every other image of the platform. It found every name in both test sets, took four other words for names, reads each text once and holds half the memory of the English model. It was not made for Estonian, for which spaCy has no model; that needs a test set of its own |
| L10-7 | The aim of 95 % for names (4) is reached with the invented sentences of the tests. For persons in their own texts, the makers of the language models give 93 % for `en_core_web_lg` and 90 % for `xx_ent_wiki_sm` | A public set of labelled texts as a second measure, and its result in the documents for the operator. Texts that must not leave have a data class that keeps them inside in any case |
| L10-8 | Until where every call has its end is a time (3.6). After a clock was set back, two cases are left in which a lost call stays without its end | Keep the epoch and the number of the first entry that is not settled instead: numbers only grow within an epoch, whatever a clock does. It needs a search by number in the current epoch, and a beginning for databases that have only the time. One change for K05 and K10, because both use `libs/go-trust/lost` |
| L10-9 | A new provider can name the credential of another one. The key of one host then goes to another, though only to one on the operator's list | One credential for one provider: K10 refuses a reference that another entry has, also a withdrawn one |
| L10-10 | K04 can admit a model before K10 has it, and nobody compares provider, version and location with the manifest. The address is not in the manifest, so whoever admits does not see where texts go | K04 asks K10 at the admission for what the catalogue has, refuses a model that is missing or differs, and shows the address. Until then the people compare (installation guide, step 11) |

---

## 11. Deviations

Where the code knowingly differs from this design.

| Design | Code | Why |
|---|---|---|
| Speech and images (2) | `POST /v1/transcriptions`, `POST /v1/speech`, the task type `image` and messages with images are answered with `k10.unavailable.not_built` | Speech belongs to stage 4 (2.1); for images see L10-5 |
| Derived tokens are charged to the K16 reservation of the assistant's step (3.3) | Every call reserves for itself | K16 has no reservation inside another one yet (K16 LLD, L16-3) |
| K10 asks K03, K13, K16 and K18 for an agent with a token of its own (3.3) | K10 exchanges the step token that it has consumed | K02 refuses to exchange a token that names an agent (K02 LLD 5.4). Until both sides agree on how a component goes on with the step, calls of agents work with the stand-in of K02, and an installation refuses them |
| A step of an agent has a `t.step` (3.3) | A step whose call is lost (3.6) has none | The entry before the call does not name the plan and the step. So the agent has nothing to cite for a second attempt (K02 LLD part 2, 5), and its plan ends at its deadline |
| K21 hears of refused step tokens (3.6) | Only `t.step` says it | The event is newer than this part of the code |
| Masking of German texts (4) | The program knows only English (L10-6). With the languages that the design wants, and that are the default, K10 refuses every call that needs a mask. An operator whose texts are all English can set the languages to `en` | Names in German texts would leave the installation without anybody noticing |
| At most 150 ms more with masking (6) | Holds for calls with up to about 5,000 bytes of text in one language | The program reads about 35,000 bytes per second and language (4.1). More workers help when many calls come at once, but not a single long one |
| Test sets per task type (5) | One for each of the seven task types of models for text (5.2) | Vectors, orders of passages, images and speech need other ways to tell right from wrong |
| Five families (1.2) | A call for `gemini` is answered with `k10.unavailable.not_built`, the other four are built | Gemini wants a proposed tool call back with a signature that came with it, and a `ToolCall` of `k10.model.v1` has no place for one |
| Providers show classical certificates, a registered exception (1.1; guideline 7.6) | `k10-adapter` accepts only certificates with ML-DSA, and no commercial provider has one yet. In front of such a provider the operator puts a TLS proxy with a certificate for the provider's host name from an authority of the operator, which is then the trust anchor; the proxy checks the provider's own certificate. It sees questions, answers and the credential and needs the same protection as the adapter. Model servers in the installation need none of this | The check that all units pass allows no exception for a single unit yet. When it does, the adapter gives up the setting `tlsauth=pq`, counts every use in `mycelvion.k10.tls.classical_handshakes`, and this row becomes the entry of the exception. Review 30 Jun 2027 |
