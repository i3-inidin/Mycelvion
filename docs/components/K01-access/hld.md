# K01 Access: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.3 (messages to people; A2A in stage 3) |
| **Build stage** | 1 (web, Teams, MCP, REST); Slack from stage 2; A2A and external entry stage 3; phone agent stage 4 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K01, 3.1 (F1, F2), I-01, I-07; [ADR-0012](../../decisions/ADR-0012.md), [ADR-0015](../../decisions/ADR-0015.md); analysis 8 (Keyportis, intermediary pattern); [K02 LLD](../K02-identity/lld.md), [K05 LLD](../K05-assistant/lld.md) |
| **LLD** | [lld.md](lld.md); part 2 [lld-external.md](lld-external.md) (outward-facing agents); part 3 [lld-voice.md](lld-voice.md) (phone agent, [ADR-0029](../../decisions/ADR-0029.md)); part 4 [lld-edge.md](lld-edge.md) (outer edge and sessions) |

## 1. Purpose

K01 is the **one door** for people and agents. Every channel ends in the same internal calls with the same token, purpose and run, so the same rules apply whether a question comes from the web, Teams, an MCP client or the REST API.

## 2. Responsibility

- **Web app** for people: questions and answers with sources and status, conversations, own delegations and agents, own budget and data, administration views for authorised roles.
- **Teams integration** as a chatbot with single sign-on via Entra ID.
- **MCP server** for agents and MCP-capable clients (tools `ask`, `search`, `cite`).
- **REST API** as the programming interface.
- **Slack** (stage 2) and **A2A** (stage 3, with agent-to-agent calls, K06 L06-2) through the same internal path.
- **External entry** for front agents (stage 3, ADR-0027) and the **phone agent** through a connected telephony provider (stage 4, ADR-0029): call control, speech through K10, deterministic AI notice, consent, verification and hand-over dialogues.
- **Messages to people:** what the platform wants to tell somebody, from workflows, incidents or requests about their own data, goes through one queue ([LLD](lld.md), 5.1).
- Sign-in through K02, token exchange per downstream component, purpose and run on every call (I-01).
- Accessibility (WCAG 2.2 AA, European Accessibility Act) and German/English UI.

## 3. Boundaries

- K01 holds no business logic: answers come from K05, knowledge from K09, decisions from K03.
- K01 stores sessions only; no content beyond what is needed to render the current view.
- K01 does not issue tokens; it holds a session and exchanges tokens at K02.
- Exceptions to "sessions only": messages to people, from the time K01 gets them until 30 days after they have run out ([LLD](lld.md), 5.1); front conversations, and with the caller's consent call transcripts and recordings, are kept under purpose `customer-service` ([part 2](lld-external.md), 7; [part 3](lld-voice.md), 9).
- K01 runs no telephony: numbers, the phone network and SIP belong to the operator's telephony provider.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Public REST API | `k01.api.v1` (OpenAPI) |
| Provided | MCP server (Streamable HTTP, MCP 2025-11-25) | `k01.mcp-tools.v1` (tool definitions, JSON Schema) |
| Provided | Sign-in and session of the web app | `k01.web.v1` (OpenAPI) |
| Provided | Messages of workflows to people; what K01 has about a person, for K17 | `k01.internal.v1` (OpenAPI) |
| Provided | Web app, Teams app | UI, no contract |
| Used | Sign-in, token exchange | `k02.access-token.v1` |
| Used | Delegations, agents (self-service) | `k02.identity.v1` |
| Used | Answers | `k05.assistant.v1` |
| Used | Retrieval and citation | `k09.retrieval.v1` |
| Used | Own budget | `k16.budget.v1` |
| Used | Explanations, catalogues | `k03.decision.v1` |
| Used | Access and erasure requests | `k17.privacy.v1`, `k17.events.v1` |
| Used | Incidents of which people have to know | `k21.report.v1` |
| Used | Evidence for sign-in sessions, front conversations and calls | `k13.evidence.v1` |
| Provided | External front API and its verification methods (stage 3) | `k01.external.v1`, `k01.verification.v1` |
| Provided | Voice adapter protocol (stage 4) | `k01.voice.v1` (AsyncAPI, WebSocket) |
| Provided | Voice line administration (stage 4) | `k01.voice-lines.v1` |
| Used | Speech to text and text to speech (stage 4) | `k10.model.v1` |
| Used | Hand-over hooks to the front agent's hand-over workflow | `k07.workflow.v1`, `receiveHook` |
| Used | Sessions of front agents (stage 3) | `k06.runtime.v1` |
| Used | Which outward features the operator has switched on | `k18.features.v1`, `k18.events.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K01-D1 | **Backend for frontend** in Go: tokens stay on the server; the browser holds an HTTP-only session cookie | No tokens in the browser; DPoP keys stay server-side |
| K01-D2 | **Web frontend** in TypeScript with React | Common skills, accessible component libraries |
| K01-D3 | **Teams adapter** as a separate TypeScript service on Microsoft's current Teams SDK (successor of the Bot Framework SDK; version to be checked at implementation) | The SDK exists for TypeScript, .NET and Python, not Go |
| K01-D4 | **MCP server** per MCP specification 2025-11-25, Streamable HTTP; K01 is the resource server, K02 the authorization server (RFC 9728 protected resource metadata) | For people's own MCP clients; intermediary tokens ≤ 5 min (K02). Agents of the platform ask K05 directly through an assistant step (ADR-0020) |
| K01-D5 | **One internal path** for all channels: channel adapters translate to the same calls to K05 and K09 | Same rules everywhere (HLD K01) |
| K01-D6 | **Phone agent through voice adapters** (ADR-0029): one adapter per telephony provider family speaks the provider-neutral `k01.voice.v1`; the front agent works in text, speech goes through K10; notice, consent, verification and hand-over are deterministic | No telephony of our own; provider choice stays open; the same rules and evidence as chat |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Session theft | HTTP-only, Secure, SameSite=Strict cookies; short idle timeout; DPoP on all downstream tokens |
| Cross-site attacks | Strict CSP, CSRF tokens, no third-party scripts |
| MCP clients with weak security | Only registered clients (dynamic registration off by default), PKCE, short tokens, scopes per tool |
| Teams tenant misconfiguration | Tenant ID pinned per installation; only the customer's tenant accepted |
| Toll fraud and call floods on the phone agent | No outgoing calls; transfers only to the line's four-eyes transfer list; limits per line and caller hash; K21 signals (part 3, 7) |
