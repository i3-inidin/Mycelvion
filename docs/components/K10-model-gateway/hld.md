# K10 Model gateway: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.3 (what is proven before and after a call, 5; interfaces, 4) |
| **Build stage** | 1 (complete, ADR-0013) |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K10, 3.1 F5, I-02, I-03, I-07, I-14, I-19, I-20; [ADR-0007](../../decisions/ADR-0007.md), [ADR-0013](../../decisions/ADR-0013.md), [ADR-0017](../../decisions/ADR-0017.md); [K03 LLD](../K03-access-decision/lld.md), [K16 HLD](../K16-costs/hld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K10 is **crossing 2**: the only route from the platform to any model. It is provider-open, routes each call to a suitable model, and makes sure that a call only reaches a model that may receive its data class, within budget, masked where required and with evidence.

## 2. Responsibility

- **Provider adapters** for commercial APIs of any origin and for locally operated models.
- **Model catalogue** with capabilities, context size, prices, data location and quality scores from our own tests.
- **Routing** by task type, complexity, cost and availability; fixed or automatic (best suitable or cheapest reachable); fallback route.
- **Data class before routing** (I-19): only models for which K03 allows `model.use` with the call's data class are candidates.
- **Rules and budgets** per area, group and user: routing rules here, budgets in K16.
- **Masking** of personal data before a call leaves the installation, and restoring it in the answer.
- **Evidence** per call (`f.model`) and cost attribution to K16.

## 3. Boundaries

- K10 does not decide access or budgets; it asks K03 and K16.
- K10 does not fetch knowledge; callers pass the evidence they got from K09.
- K10 does not change model weights (I-14) and does not store prompts or answers beyond the call, except as hashes in evidence.
- Admission of a model (approved for use) is the registry's (K04); K10 holds the technical description and measurements.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Generation, embeddings, reranking, model list | `k10.model.v1` (OpenAPI) |
| Provided | Speech to text and text to speech for the phone agent (stage 4, ADR-0029) | `k10.model.v1` (`/v1/transcriptions`, `/v1/speech`) |
| Provided | Catalogue and routing administration | `k10.model.v1` (admin part) |
| Provided | Events: provider state, provider or model added, changed or withdrawn, routing rules of an area changed, quality, step token refused | `k10.events.v1` (AsyncAPI) |
| Inside | Decided calls from the gateway to the unit that calls the providers (LLD 1.1) | `k10.provider.v1` (OpenAPI) |
| Used | Hosts of providers to which calls may go, languages and own patterns for masking, from the operator | `k10.configuration.v1` (JSON Schema) |
| Used | `model.use` decisions | `k03.decision.v1` |
| Used | Reservations and commits | `k16.budget.v1` |
| Used | Model admission | `k04.registry.v1` |
| Used | Groups of a person, for routing rules | `k02.identity.v1` (`getFacts`) |
| Used | Evidence | `k13.evidence.v1` |
| Used | Provider credentials (secrets) | `k18.secrets.v1` |
| Used | Halt | `k14.halt.v1` |

## 5. Invariants carried by K10

| Invariant | K10's contribution |
|---|---|
| I-02 Models only through crossing 2 | Egress to providers only from K10; network policy blocks others |
| I-19 Data class before routing | Candidates filtered by K03 `model.use` before any scoring |
| I-03 No proof, no crossing | `f.model` before a provider gets anything, and once more with the end of the call before the answer is returned. Without the first nothing leaves, without the second nobody gets the answer |
| I-14 No weight changes from use | No fine-tuning path from usage data |
| I-20 No cloud dependency | Local models via OpenAI-compatible servers (e.g. vLLM) at every site |

## 6. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K10-D1 | **Own gateway in Go**; provider-neutral internal API; adapters per provider family | Data class, K03, K16, masking and evidence are the core; existing proxies (LiteLLM, Envoy AI Gateway) cover routing but not these checks; the adapter layer may reuse their provider mappings |
| K10-D2 | **Two-phase routing:** hard filter (data class, admission, capability, context, budget) then scoring (quality per task type, cost, latency, health) | Hard limits can never be traded against price or quality |
| K10-D3 | **Masking by reversible pseudonymisation** per call, using Microsoft Presidio (MIT) recognisers plus area-specific patterns | Personal data does not leave the installation for providers that are not allowed to receive it; answers stay readable |
| K10-D4 | **Budget reservation before the call**, commit after (K16) | Hard stop without overshooting by long answers |
| K10-D5 | **Quality scores from our own test sets** per task type, refreshed weekly and on every new model version | Automatic routing needs measured quality, not vendor claims |

## 7. Risks

| Risk | Countermeasure |
|---|---|
| Data sent to a provider that may not receive it | Filter before scoring; K03 decision per candidate; egress allow-list per provider; tests per data class |
| Provider outage | Health checks, circuit breaker, fallback chain within the allowed set |
| Masking misses personal data | Conservative defaults: unmasked calls only to providers allowed for `restricted`; measurement of recognisers |
| Cost overrun | Reservation, hard stop, per-call maximum tokens |
| Prompt injection via evidence | Outside K10's decision; evidence is marked untrusted in the request so providers' system prompts and K05 can separate it |
