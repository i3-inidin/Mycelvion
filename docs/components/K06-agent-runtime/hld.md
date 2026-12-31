# K06 Agent runtime: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.4 (sandboxes behind a port of the controller, K06-D1; operator features among the interfaces, ADR-0028) |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K06, I-07, I-16; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0019](../../decisions/ADR-0019.md); [K02 LLD](../K02-identity/lld.md) 5.3 and 5.5, [K03 LLD](../K03-access-decision/lld.md), [K04 LLD](../K04-registry-marketplace/lld.md), [K11 LLD](../K11-action-gateway/lld.md), [K14 LLD](../K14-kill-switch/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K06 runs agent sessions. Every session runs **isolated**, on behalf of exactly one person, with a delegation that this person granted themselves. A session has **at most two of three** properties: untrusted input, sensitive data, external effect (I-07).

## 2. Responsibility

- Start, run and end sessions: interactive (the person is present, through K01) or started by a trigger (with a standing delegation granted in advance and limited in time).
- Isolate each session in its own sandbox, with no network path except through the K06 session proxy.
- Run the agent loop: model calls (K10), knowledge (K09), memory (K12), actions (K11), each with the session's own token from K02.
- Enforce the **rule of two** in the session proxy and pass the session flags to K03 for every decision.
- Manage triggers: schedule, event, manual.
- Stop sessions on K14 halts, K04 revalidation, budget exhaustion or delegation revocation.

## 3. Boundaries

- K06 runs only admitted agent versions (K04). Agents are configuration (instructions, model, tools, skills, knowledge spaces, limits) executed by the platform's agent loop; **no customer code runs in stage 2**.
- K06 never holds rights; every crossing decides with the person's rights ∩ delegation ∩ admission (I-16).
- Workflows with several steps and human approvals belong to K07; K06 runs a single agent session as one step.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Sessions, messages, steps, triggers | `k06.runtime.v1` (OpenAPI) |
| Provided | Events: session started, blocked, ended; trigger fired | `k06.events.v1` (AsyncAPI) |
| Provided | Session flags to crossings | Header `Mycelvion-Session`, set only by the session proxy; K03 context `session` |
| Used | Runtimes, token exchange, task grants | `k02.identity.v1`, `k02.access-token.v1` |
| Used | Admission and limits | `k04.registry.v1` |
| Used | Knowledge, models, actions, memory | `k09.retrieval.v1`, `k10.model.v1`, `k11.action.v1`, `k12.experience.v1` |
| Used | Data key for what a session keeps | `k18.key-service.v1` |
| Used | Budget reservation | `k16.budget.v1` |
| Used | Which operator features are on (ADR-0028) | `k18.features.v1` |
| Consumed | Halts, admission changes, delegation revocations, switched features | `k14.events.v1`, `k04.events.v1`, `k02.events.v1`, `k18.events.v1` |
| Used | Evidence | `k13.evidence.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K06-D1 | **Go** controller and session proxy; sandboxes with **gVisor** (`runsc`), Kata Containers as an alternative per site. The controller has **one port** that says what a sandbox has to give (LLD 1.1); behind it an adapter for the runtime of the installation, on Kubernetes **`kubernetes-sigs/agent-sandbox`** (templates, warm pools, claims) | Strong isolation without a VM fleet; no escape-class CVE for gVisor in 24 months; warm pools shorten session start (ADR-0019); the same demands on every runtime |
| K06-D2 | **One sandbox per session**, destroyed at the end; no shared file system, no state outside K12 | Isolation, no cross-session leaks |
| K06-D3 | **Session proxy is the only egress**; it tracks the three flags monotonically and refuses a call that would add the third | I-07 cannot rely on the model's good behaviour |
| K06-D4 | **Flags travel to K03** in the context (`session`), with baseline forbid rules; crossings accept the header only from the proxy's SPIFFE ID | Defence in depth: proxy and K03 both enforce |
| K06-D5 | **Agents are configuration**, run by one agent loop in the platform | No arbitrary code; reviewable in K04 and K08 |
| K06-D6 | **Triggers only with a standing delegation** of the person the agent acts for, narrowed to one task grant per run (≤ 1 h) | ADR-0004; the user confirms only for themselves |
| K06-D7 | **Structured extraction** as an allowed way out of the rule of two: a sub-session reads untrusted content and returns only schema-limited values (enums, numbers, ids, dates); free text stays untrusted | Lets an agent act on external input without carrying injected text |
| K06-D8 | **Answer seal:** the hash of every answer is written to K13 before the answer is released; if the write fails, the answer is not released | Every answer a person saw can be proven later |
| K06-D9 | **Schedules state their time semantics** (time zone, daylight saving, catch-up, lateness) and fire at most once per scheduled time; every start path, including manual start, passes the same checks | No silent shifts, double runs or bypass of checks (ADR-0019) |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Prompt injection through documents or mail | Rule of two, structured extraction, K11 rulebook and K20 guardians at the action |
| Sandbox escape | gVisor, no privileges, read-only root, seccomp, no service account token, network only to the proxy; warm sandboxes hold no keys or data before they are claimed |
| Runaway agent | Step and time limits, K16 reservations, K14 halts within 5 s, K21 anomalies |
| Trigger floods | Rate limits per trigger and agent, de-duplication by event id |
