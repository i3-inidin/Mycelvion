# K02 Identity: high-level design

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.2 (ADR-0020) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K02, 3.3, 4.4, 5.1, I-01, I-06, I-13, I-15, I-16; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0012](../../decisions/ADR-0012.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0015](../../decisions/ADR-0015.md), [ADR-0017](../../decisions/ADR-0017.md); analysis 2 (Custos), 8 (Keyportis); [K18 LLD](../K18-keys-package-operations/lld.md), [K13 LLD](../K13-evidence-chain/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K02 answers "who is this, and on whose behalf does it act?" for every call in the platform. People come from the customer's existing identity management (IDM). Agents get their own identity, but act only on behalf of a person, with rights that person delegated. K02 turns both into short-lived **access tokens** that every component can verify.

## 2. Responsibility

- **People:** sign-in through the customer's IDM via OIDC or SAML; users and groups provisioned via SCIM 2.0; independent of the product (Entra ID, Google Workspace, Keycloak, others). A bundled IDM is offered only for customers without one.
- **Directory:** people, services and agents as identities with stable **pseudonyms**; areas strictly separated (I-15). Real names stay inside K02.
- **Agent identity** (Custos pattern): three tiers, definition, deployment and runtime. Owner, responsible person, autonomy ceiling and maximum duration are mandatory. Each runtime has its own short-lived key.
- **Delegation:** a persistent record from exactly one person to exactly one agent, with scope, reason, expiry, review date and revocation. Only people delegate; agent-to-agent delegation and passing on received rights are forbidden (I-06).
- **Access tokens** (Keyportis pattern, RFC 8693): one audience, scope that only shrinks, bound to the caller's key, at most 5 minutes for intermediaries. Agents get single-use step tokens, one per step of a signed task plan, at most 30 s for reads and 180 s for model calls and writes (ADR-0020). No refresh tokens for agents.
- **Oversight:** checked at every token exchange, not only by a clean-up job: the responsible person must be active and the oversight must not be overdue.
- **Revocation:** with a cut-off time per person and per agent; a re-hired person gets new tokens, old ones stay invalid.
- **Mandates, task plans and standing orders** (ADR-0020): a delegation only allows the agent to obtain a right for a mandate; K02 checks and has signed the agent's task plan, and records standing orders the person signs.
- **User context:** keeps the person's IDM session token in memory for the session only, so that K09 and K11 can use Microsoft Graph On-Behalf-Of for one plan step (ADR-0015). No refresh token is stored; scheduled runs use the crossing's narrowed application permission.

## 3. Boundaries

- K02 says who someone is and what they delegated. **K03 decides** whether an action is allowed (I-18). K02 supplies the facts: state, groups, areas, delegations.
- K02 issues **access tokens only**. Action tokens come from K19 (stage 2). An access token never authorises an action on its own.
- K02 holds **no private key**. All tokens are signed by the K18 key service (ADR-0017).
- K02 does not manage passwords of the customer's people. The customer's IDM stays authoritative.
- Admission of an agent to run (registry, K04) is a separate limit (I-16); K02 checks it but does not grant it.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | OIDC provider for the platform (sign-in for K01, discovery, token endpoint with token exchange) | `k02.access-token.v1` (OIDC, OAuth 2.0, RFC 8693, RFC 9449) |
| Provided | Directory, agents, deployments, runtimes, delegations, task grants, task plans, standing orders, order keys | `k02.identity.v1` (OpenAPI) |
| Provided | SCIM 2.0 server for users and groups from the customer's IDM | RFC 7643, RFC 7644 |
| Provided | Events: person provisioned and deprovisioned, delegation created and revoked, runtime started and stopped, cut-off | `k02.events.v1` (AsyncAPI) |
| Used | Customer's IDM: OIDC or SAML sign-in, SCIM push, Entra ID for Teams | external |
| Used | Signing of tokens and task plans; the person's order key (ring `k02.order`) | `k18.key-service.v1` |
| Used | Certificates of its callers and its own | `k22.certificates.v1` |
| Used | Evidence entries for every exchange, delegation and revocation | `k13.evidence.v1` |
| Used | Agent admission (minimal in stage 1) | `k04.registry.v1` (planned) |
| Used | Halts | `k14.halt.v1` |

## 5. Dependencies

External IDM, K18 and K13. K04 in stage 1 only as the minimal registry of agents and models. Every other component depends on K02.

## 6. Invariants carried by K02

| Invariant | K02's contribution |
|---|---|
| I-01 Identity, principal, purpose on every call | Every access token names `sub` (principal) and, for agents, `act` |
| I-06 Only people delegate | Delegations only from people; agent-to-agent forbidden; no passing on |
| I-13 Personal store only for the user | User assertions and the person's order key used only for a matching `sub` and a live or fresh sign-in |
| I-22 Approvals, not permissions | Agents get step tokens only; credentials stay with the crossings |
| I-23 No self-issued credential | K02 needs no token of its own to reach K18 or K13; callers are recognised by K22 certificate |
| I-15 Areas separated | Area in every identity and token; no token covers two areas |
| I-16 Three limits | Token exchange checks user state, delegation scope and agent admission |
| I-03 No proof, no crossing | No token is issued without a K13 entry |

## 7. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K02-D1 | **Own identity core** in Go, acting as OIDC provider for the platform and as OIDC/SAML client to the customer's IDM | Agents, delegations and `act` tokens are the core of Mycelvion and are not covered by existing products (comparison in LLD 2) |
| K02-D2 | **Keycloak only as an optional bundled IDM** for customers without their own, connected like any external IDM | Keeps K02 uniform; Keycloak stays replaceable |
| K02-D3 | **Keyportis patterns, not Keyportis itself**; Custos patterns for agents and delegation | Analysis 8.6 and 2.6: Keyportis lacks external IDMs and a delegation source; Custos is Python with its own directory and crypto |
| K02-D4 | **Pseudonyms** for every identity in tokens and evidence; real names only in K02, encrypted | I-12, K13 field rules; GDPR |
| K02-D5 | Access tokens as **JWT** (RFC 9068 profile), **DPoP-bound** (RFC 9449), signed with **ML-DSA-65** (RFC 9964) via K18; runtime DPoP keys are ML-DSA-65 too | Verifiable by every component and by guardians without calling K02; internal tokens are post-quantum by default (ADR-0018). Tokens for external verifiers only use the registered exception `k02.external-token` (ES256) |
| K02-D6 | Agent tokens at most **2 minutes**, intermediaries at most **5 minutes**, people's internal tokens 5 minutes | ADR-0017; revocation takes effect quickly without online checks |

## 8. Risks

| Risk | Countermeasure |
|---|---|
| K02 outage blocks all calls | ≥ 2 instances, stateless token exchange, database highly available; tokens verifiable offline |
| Customer's IDM does not support SCIM | Just-in-time provisioning at sign-in plus periodic reconciliation via the IDM's API (e.g. Microsoft Graph) |
| Revocation in the IDM arrives late | SCIM push; cut-off times; short token lifetimes; reconciliation every 15 minutes |
| Theft of an agent token | DPoP binding to the runtime key; 2-minute lifetime; one audience |
| Session tokens as a valuable target | Held in memory for the session only, never stored; released only to K09 and K11 for one open plan step and a matching `sub` |
