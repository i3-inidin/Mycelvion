# K01 Access: low-level design

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.3 (plans, standing orders, order keys, assistant steps, [ADR-0020](../../decisions/ADR-0020.md)) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k01-api.openapi.yaml`](../../../contracts/k01-api.openapi.yaml), [`k01-mcp-tools.json`](../../../contracts/k01-mcp-tools.json); evidence types `k01.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  B[Browser] -- session cookie --> BFF[Web BFF<br/>Go]
  T[Microsoft Teams] -- Teams activities --> TA[Teams adapter<br/>TypeScript]
  M[MCP clients, agents] -- MCP Streamable HTTP, OAuth --> MCP[MCP server<br/>Go]
  R[REST clients] -- OAuth, DPoP --> API[REST gateway<br/>Go]
  BFF & TA & MCP & API --> CORE[Channel core<br/>token exchange, purpose, run]
  CORE --> K02[K02] & K05[K05] & K09[K09] & K16[K16] & K03[K03] & K17[K17]
  BFF --> S[(Sessions<br/>PostgreSQL)]
```

| Building block | Task | Technology |
|---|---|---|
| Web frontend | Single-page app: chat, sources, status, conversations, delegations, own data, administration views | TypeScript, React; static files served by the BFF |
| Web BFF | Sign-in (code flow with PKCE and DPoP at K02), session, API for the frontend | Go |
| Teams adapter | Receives Teams activities, SSO token exchange, renders answers as Adaptive Cards | TypeScript, Teams SDK |
| MCP server | Tools `ask`, `search`, `cite`; OAuth resource server | Go; official MCP Go SDK (to be checked at implementation) |
| REST gateway | Public API `k01.api.v1` | Go |
| Channel core | Shared library: token exchange per audience, purpose, run ID, `traceparent`, uniform errors | Go |
| Session store | Sessions with references to K02 tokens (encrypted) | PostgreSQL |

All Go parts ship in one binary with four deployments (`k01-web`, `k01-mcp`, `k01-api`, plus the TypeScript `k01-teams`).

---

## 2. Channels

### 2.1 Web

1. The browser opens the app; the BFF has no session and redirects to K02 `/v1/authorize` (code flow, PKCE, `dpop_jkt` of the BFF instance key).
2. K02 federates to the customer's IDM; the BFF receives the code and exchanges it (K02 LLD 5.1).
3. The BFF creates a session (random 256-bit ID in an HTTP-only, Secure, SameSite=Strict cookie, idle 30 min, absolute 8 h) and stores the person's access token reference encrypted.
4. For each frontend call, the channel core exchanges the session's token for one with the needed audience (`k05`, `k09`, …), adds `Mycelvion-Purpose` (from the view: `answer-question`, `personal-memory`, `audit`, …) and a new `Mycelvion-Run`.
5. Sign-out deletes the session and its tokens and tells K02, which drops the person's session token from its session store; interactive plans of that person can then no longer use On-Behalf-Of (K02 LLD 5.6).

**Security headers:** CSP `default-src 'self'` without inline scripts, HSTS, `frame-ancestors 'none'` (the Teams tab is a separate origin allow-list), CSRF token on state-changing requests.

### 2.2 Teams

- The Teams app (manifest per installation) uses **single sign-on**: Teams supplies an Entra ID token for the app; the adapter passes it to K02 as `subject_token` (K02 LLD 5.2) and receives the person's access token.
- The adapter accepts activities only from the customer's tenant (tenant ID pinned) and validates Microsoft's activity signatures.
- Questions go to K05 with channel `teams`; answers are rendered as Adaptive Cards with claims, sources (links into the source systems) and status; abstentions are shown with their reason class.
- Feedback buttons on each answer go to K05 feedback.
- Proactive messages (e.g. delegation review due, K02 event) are sent through the same adapter.

### 2.3 MCP

- Endpoint `/mcp` with Streamable HTTP transport (MCP 2025-11-25).
- **Authorization:** K01 publishes protected resource metadata (RFC 9728) naming K02 as authorization server. Clients obtain tokens with audience `k01-mcp` via code flow with PKCE. The MCP server serves people's own clients; tokens with an agent in the actor chain are refused, because agents use single-use step tokens addressed to the crossing itself (agents ask K05 through an assistant step, K02 LLD part 2, 4.1). Dynamic client registration is off by default; clients are registered by an administrator.
- **Tools** ([`k01-mcp-tools.json`](../../../contracts/k01-mcp-tools.json)):

| Tool | Calls | Scope needed |
|---|---|---|
| `ask` | K05 question in a new or given conversation | `read:knowledge` |
| `search` | K09 retrieval, returns passages with citations | `read:knowledge` |
| `cite` | K09 passage by ID | `read:knowledge` |
| `request` | Inbound request to a person's agent (2.6) | none of the caller's; the receiving person's inbound order decides |

- K01 exchanges the incoming token as an **intermediary** (K02 LLD 5.4): the outgoing token names K01's MCP server in the `act` chain, lives ≤ 5 min, and never exceeds the incoming scope.
- Tool results carry passages as untrusted content; K01 adds no instructions to them.

### 2.4 REST

`k01.api.v1` exposes the same functions as the web app for programs: ask, conversations, search, cite, own delegations, own budget, own data requests. OAuth with DPoP; tokens with audience `k01-api`.

### 2.5 Slack and A2A (stage 2)

Slack follows the Teams adapter pattern (Slack app, sign-in via the customer IDM, tokens through K02). A2A exposes the assistant as an A2A agent card with the same tools as MCP. Both are adapters on the channel core; no new rules.

---

### 2.6 Inbound agent requests and disclosure (ADR-0022)

- **Inbound:** people, registered external clients and platform agents ask a person's agent through MCP `request`, A2A or `POST /api/v1/agents/{agent}/requests`. K01 records `t.request`, asks K02 for the person's inbound order and hands a covered request to K06 (mandate `agent_request`); otherwise it puts it into the person's inbox (3). The caller's token gives the request no rights; platform agents send it with a `disclose` step token (target `k01:agent/<agent>`), because the request text leaves their person.
- **Disclosure crossing:** answers to inbound requests leave only through K01 with a `disclose` step token of the receiving agent's plan. K01 consumes it once, compares the answer's data classes and sources with the step's `disclose` scopes, releases the covered part to the requester only, and writes `t.step` and `t.request` (`answered`, what was disclosed).
- External agents are requesters only; they never receive step tokens or act inside the platform.
- **Delivery to the principal:** results of an agent for its own person (e.g. the 8:00 summary) arrive with a `deliver` step token, target `k01:principal` (K02 LLD part 2, 4.3). K01 consumes it once, posts the content as plain text with links shown in full into the principal's own conversation, Teams chat or web inbox, never to anyone else, and writes `t.step`.

---

## 3. Self-service views

| View | Function | Backend |
|---|---|---|
| Delegations | Create, review, revoke own delegations to agents (only for oneself, K02 LLD 5.5); each change asks for a fresh sign-in at the IDM (at most 5 minutes); shows the IDM's capability class | K02 |
| Task plans | Shows the agent's plan in interactive sessions before a step that writes or leaves the person's own data, the state of each step, and what failed after a second failure | K02, K06 |
| Standing orders | Create, sign, list and revoke own standing orders: content in plain words, own resources only, schedule or inbound rule (requesters, disclosure scopes, daily limit), expiry (at most 90 days), delivery; signing with the passkey after a fresh sign-in (K02 LLD part 2, 6) | K02, K06 |
| Order key | Enrol and revoke the person's order key: WebAuthn registration of a passkey on the device; the K18 half is created by K02 | K02 |
| Inbound requests | Inbox of requests to the person's agents that no inbound order covers (accept or decline); log of every answered request with what was disclosed to whom | K01, K02, K06 |
| My agents | Agents the person owns or is responsible for; reviews | K02 |
| My budget | Own consumption against budgets | K16 |
| My data | Request access or erasure; see personal memory | K17, K12 |
| Explanations | Why was something denied? Only via K17 (own case) or for reviewers | K03 |
| Administration | Policy sets, catalogues, sources, routing rules, budgets, halts, for authorised roles | K03, K09, K10, K16, K14 |

Administration functions show only what the person may do; every action still goes through the owning component's checks.

---

## 4. Pilot mode (K17)

If the installation is in pilot mode, K01 shows a banner, limits access to pilot groups (via K03 policy), and offers the AI fact sheet from K17 on every page.

---

## 5. Operations

| Item | Value |
|---|---|
| Instances | 2–3 per deployment |
| Overhead target | p95 ≤ 50 ms added to downstream calls |
| Rate limits | Per person and per client: 60 questions/min, 600 API calls/min (configurable) |
| Accessibility | WCAG 2.2 AA; automated checks in CI, manual audit before release |
| Languages | German and English UI |

---

## 6. Failure cases

| Failure | Behaviour |
|---|---|
| K02 down | No new sign-ins; existing sessions work until tokens can no longer be exchanged, then a clear message |
| K05 down or halted | "Assistant unavailable" (not an empty answer) |
| Teams service issues | Web stays available; the adapter retries delivery per Teams guidance |
| Halt by K14 | Banner with the scope of the halt; affected functions disabled |

---

## 7. Security

- No tokens or session IDs in logs; no content in logs.
- Uniform error pages; denial reasons are never shown (only abstention classes and halts).
- File uploads are not accepted in stage 1 (knowledge enters only through K09 sources).
- Dependency allow-list for the frontend; SBOM; no CDN.

---

## 8. Tests

End-to-end tests per channel (web, Teams test tenant, MCP conformance against the reference client, REST contract tests); accessibility checks; security tests (CSRF, CSP, session fixation, token leakage, WebAuthn challenge bound to the order content, signing refused with a stale sign-in); the same question through all channels gives the same answer and the same evidence.

---

## 9. Open points

| No. | Point | Proposal |
|---|---|---|
| L01-1 | Teams SDK choice (Teams SDK or Microsoft 365 Agents SDK) | Check at implementation; adapter interface stays the same |
| L01-2 | MCP dynamic client registration | Off by default; enable per installation only with K03 policy for registered client types |
| L01-3 | Passkeys | Sign-in passkeys only via the IDM (Keycloak or the customer's). The order key passkey is a separate WebAuthn credential that only signs standing orders; K01 runs the browser ceremony, K02 stores the public key; it never authenticates a session |
