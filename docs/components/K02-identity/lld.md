# K02 Identity: low-level design

| | |
|---|---|
| **Version** | 14 Dec 2026, draft 0.1 |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k02-identity.openapi.yaml`](../../../contracts/k02-identity.openapi.yaml), [`k02-access-token.schema.yaml`](../../../contracts/k02-access-token.schema.yaml), [`k02-events.asyncapi.yaml`](../../../contracts/k02-events.asyncapi.yaml); evidence types `k02.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  IDM[Customer IDM<br/>Entra ID, Google, Keycloak, ...] -- OIDC / SAML sign-in --> F[Federation<br/>OIDC/SAML client]
  IDM -- SCIM 2.0 push --> S[SCIM server]
  K01[K01 access] -- authorization code + PKCE --> P[OIDC provider<br/>and token service]
  R[Agent runtimes] -- token exchange, DPoP --> P
  F --> D[(Directory<br/>PostgreSQL)]
  S --> D
  A[Agent and delegation API] --> D
  P --> D
  P -->|sign| K18[K18 key service]
  V[Upstream token vault] -->|encrypt user-bound| K18
  P --> V
  P & S & A -->|entries| K13[K13 evidence chain]
  REC[Reconciler<br/>every 15 min] --> IDM
  REC --> D
  D --> EV[Events<br/>k02.events.v1]
```

| Building block | Task | Technology |
|---|---|---|
| OIDC provider and token service | Sign-in for K01, discovery, JWKS proxy, token endpoint with token exchange (RFC 8693), DPoP checks | Go; `zitadel/oidc` (Apache-2.0) for the protocol layer, `go-jose` for JOSE |
| Federation | OIDC and SAML client to the customer's IDM; just-in-time provisioning | Go; `zitadel/oidc` RP, `crewjam/saml` (BSD-2-Clause) |
| SCIM server | Users and groups from the IDM (RFC 7643/7644) | Go; `elimity-com/scim` (MIT) or own thin layer (L02-4) |
| Agent and delegation API | Definitions, deployments, runtimes, delegations, task grants, oversight reviews | Go; OpenAPI `k02.identity.v1` |
| Directory | Persistent state | PostgreSQL 16+ (CloudNativePG), shared cluster with its own database |
| Upstream token vault | Stores the user's IDM tokens encrypted for Graph On-Behalf-Of | Go; encryption via K18 ring `k02.upstream/<pseudonym>` |
| Reconciler | Compares the directory with the IDM, catches missed SCIM calls | Go; Microsoft Graph, Google Admin SDK, SCIM GET |

All building blocks ship as **one Go binary** with three deployments (`k02-token`, `k02-directory`, `k02-reconciler`), so the hot path (token exchange) scales independently. Library versions are fixed at implementation and checked against current releases; the names above are candidates.

**Language (ADR-0001):** Go. The mature OIDC, SAML, SCIM and JOSE libraries under permissive licences are in Go, and K13 already uses Go. Custos (Python) and Keyportis are sources of patterns, not of code (K02-D3).

---

## 2. Build or adopt

| Option | Agents and delegation | `act` tokens, RFC 8693 | DPoP | External IDMs | Verdict |
|---|---|---|---|---|---|
| **Own core (chosen)** | Native, per Custos pattern | Native, with `act` and delegation check | Native | OIDC, SAML, SCIM | Fits; effort is the protocol layer, covered by libraries |
| Keycloak as K02 | Would need an extension per flow (SPI in Java) | Standard token exchange exists since 26.2, but without `act`/delegation semantics (to be checked) | Official since 26.4 (to be checked) | Identity brokering, good | Too much custom Java for the core; Keycloak stays an option as bundled IDM (K02-D2) |
| Keyportis as K02 | Not present | Token exchange pattern present | Present | No external IDM | Patterns adopted (scope narrowing, one audience, cnf binding); analysis 8.6 |
| Custos as K02 | Present (three tiers) | Own token format | No | Own directory | Patterns adopted (three tiers, mandatory owner, oversight at exchange); analysis 2.6 |

Keycloak facts could not be verified because keycloak.org is not reachable from the working environment; they are marked L02-2.

---

## 3. Data model

### 3.1 Identities and pseudonyms

Every identity has a **pseudonym** that is the only name used outside K02:

| Kind | Pseudonym | Example |
|---|---|---|
| Person | `p-` + 26 characters Crockford base32 of a random 128-bit value | `p-01jx7k3m9q2w5e8r1t4y6u0i3o` |
| Agent definition | `a-` + same | `a-…` |
| Service identity (component, connector) | `s-` + component or service name | `s-k09`, `s-k09-sharepoint` |

Pseudonyms are random, never derived from names or IDM IDs, and never reused. The mapping to real names (display name, e-mail, IDM object ID) lives only in K02's directory, with the name fields encrypted by `k02.data` (K18 data key, envelope encryption per row). Erasure of a person (K17) destroys the row's data key; the pseudonym stays as a tombstone so that evidence entries remain verifiable.

### 3.2 Tables

```mermaid
erDiagram
  PERSON ||--o{ MEMBERSHIP : has
  GROUP ||--o{ MEMBERSHIP : has
  PERSON ||--o{ AGENT_DEFINITION : "owns / responsible for"
  AGENT_DEFINITION ||--o{ DEPLOYMENT : has
  DEPLOYMENT ||--o{ RUNTIME : starts
  PERSON ||--o{ DELEGATION : grants
  AGENT_DEFINITION ||--o{ DELEGATION : receives
  DELEGATION ||--o{ TASK_GRANT : narrows
  PERSON ||--o| UPSTREAM_TOKEN : has
  AGENT_DEFINITION ||--o{ OVERSIGHT_REVIEW : has
```

| Table | Main fields | Notes |
|---|---|---|
| `person` | pseudonym, idm_issuer, idm_subject (unique pair), name_enc, email_enc, areas[], state `active / suspended / deprovisioned / erased`, `revoked_before`, created, updated | `revoked_before` is the cut-off: tokens with `auth_time` or `iat` before it are invalid |
| `group` | id, idm_id, display_name, area | Groups only ever belong to one area |
| `membership` | person, group, source `scim / jit / reconcile` | |
| `service_identity` | pseudonym, component, spiffe_id, areas[] | Created at installation by K18/K14 |
| `agent_definition` | pseudonym, name, owner (person), responsible (person), area, autonomy_ceiling `assist / supervised / unattended`, max_runtime, allowed_scopes[], admission_ref (K04), qualification_review_due, oversight_review_due, state `draft / active / suspended / retired`, `revoked_before` | Owner and responsible person are mandatory and may be the same person |
| `deployment` | id, agent, version_ref (image digest), environment, admission_ref, state | One definition, several deployments (e.g. test and production) |
| `runtime` | id, deployment, public_jwk_thumbprint, started, expires, state `running / stopped / killed` | Ephemeral key per runtime; at most `max_runtime` |
| `delegation` | id, delegator (person), agent, scopes[] (`action:resource`), reason (code + short text), task_ref, mode `interactive / standing`, autonomy `assist / supervised / unattended` ≤ ceiling, valid_from, expires, review_due, revoked_at, revoked_reason | Standing delegations at most 90 days, review every 30 days (configurable lower) |
| `task_grant` | id, delegation, scopes[] ⊆ delegation, run, expires ≤ 1 h | Narrows a standing delegation to one task |
| `oversight_review` | id, agent, reviewer, kind `qualification / oversight`, result, time, evidence_ref | EU AI Act Art. 14 and 26 support |
| `upstream_token` | person, idm_issuer, ciphertext, key_ref, expires, refreshed, state `valid / reauth_required` | One row per person and IDM |
| `jti_seen` | jti, expires | Replay protection for actor tokens and DPoP proofs, kept until expiry |

All writes to `person.state`, `delegation`, `runtime` and `oversight_review` produce a K13 entry in the same transaction boundary (outbox pattern, see 7.2).

### 3.3 Areas

Every person, group, agent and service has one or more **areas** (I-15). A token carries **exactly one** area. A person in two areas gets two tokens when needed; a delegation is always in the agent's single area. Agent definitions belong to exactly one area.

---

## 4. Access token

### 4.1 Format

JWT per RFC 9068 (`typ: at+jwt`), signed ML-DSA-65 (RFC 9964, `alg: ML-DSA-65`) via K18 key `k02.access-token` (header `kid` = KeyRef). An access token is about 5 KB; the interface catalogue (section 3) sets header limits accordingly. Verifiers accept only `ML-DSA-65` for this token type (guideline 7.6). Tokens that an external system must verify are signed with `k02.external-token` (ES256), a registered exception listed in the CBOM; they are never accepted by Mycelvion components. Schema: [`k02-access-token.schema.yaml`](../../../contracts/k02-access-token.schema.yaml).

```json
{
  "iss": "https://id.customer-a.mycelvion.example",
  "sub": "p-01jx7k3m9q2w5e8r1t4y6u0i3o",
  "act": { "sub": "a-01jx7m2c4v6b8n0m1k3j5h7g9f", "rt": "0193c9a2-…" },
  "aud": "k09",
  "scope": "knowledge:read",
  "area": "sales",
  "del": "0193c9a1-…",
  "aut": "supervised",
  "cnf": { "jkt": "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I" },
  "client_id": "s-k01",
  "auth_time": 1797253200,
  "iat": 1797253262,
  "exp": 1797253382,
  "jti": "0193c9a3-…"
}
```

| Claim | Meaning | Rule |
|---|---|---|
| `sub` | Principal (person pseudonym) or, for background jobs, a service | Always set (I-01) |
| `act` | Current actor per RFC 8693 4.1: the agent (`sub` = agent pseudonym, `rt` = runtime id). If an intermediary (MCP server, tool gateway) exchanges the token, it becomes the outer `act` and the agent moves into a nested `act` | Never deeper than two levels; no `act` for a person acting directly |
| `aud` | Exactly one component (`k03`, `k09`, …) | Arrays are rejected by verifiers |
| `scope` | Space-separated `action:resource` | Only ever narrower than the input (subset) |
| `area` | One area | Must be in the person's and the agent's areas |
| `del` | Delegation id | Mandatory whenever an agent appears in the `act` chain |
| `aut` | Effective autonomy: min(delegation, ceiling) | K03 and K11 read it |
| `cnf.jkt` | DPoP key thumbprint (RFC 9449, RFC 7638) | Mandatory for agents and intermediaries; for K01 sessions the K01 instance key |
| `auth_time` | Time of the person's sign-in | Compared with `revoked_before` |

### 4.2 Lifetimes

| Token holder | Lifetime | Refresh |
|---|---|---|
| Person via K01 (internal) | 5 min | K01 exchanges again with its session; session up to 8 h, idle 30 min (configurable) |
| Agent runtime | ≤ 2 min, never beyond delegation or task grant expiry | None; new exchange with a fresh actor token |
| Intermediary (MCP, tool) | ≤ 5 min and ≤ remaining lifetime of the input token | None |
| Service (component) for background jobs | 5 min | Via client credentials with mTLS (RFC 8705) |

### 4.3 Verification by components

Components verify **offline**: signature against the JWKS (`/v1/jwks`, cached ≤ 5 min, served from K18's `k18.verification-keys.v1`), `aud` equals the own component, `exp` with ≤ 30 s clock skew, DPoP proof (method, URL, `ath`, `jti`, `iat` ≤ 60 s), and `iat ≥ revoked_before` from the revocation list (see 6.4). A shared Go and Rust verifier library is part of the K02 deliverable (`mycelvion/tokencheck`).

---

## 5. Flows

### 5.1 Person signs in (web, via K01)

```mermaid
sequenceDiagram
  participant U as User
  participant K01 as K01 access
  participant K02 as K02
  participant IDM as Customer IDM
  U->>K01: open
  K01->>K02: /authorize (code + PKCE, DPoP key of K01)
  K02->>IDM: OIDC or SAML redirect
  IDM-->>K02: id_token / assertion
  K02->>K02: map to person (idm_issuer, idm_subject), check state, JIT if new and allowed
  K02->>K13: k02.sign-in
  K02-->>K01: code
  K01->>K02: /token (code, PKCE, DPoP)
  K02-->>K01: access token (aud k01) + id_token (pseudonym only)
```

K01 then exchanges its own token for audience-specific tokens (`aud=k05`, …) via token exchange (5.4). If the IDM delivers the Entra ID access token with a refresh token, K02 stores it in the upstream vault (5.6).

### 5.2 Teams

Teams delivers an Entra ID token for the bot (SSO). K01 forwards it to K02 as `subject_token` (`urn:ietf:params:oauth:token-type:jwt`, issuer = the customer's Entra tenant). K02 checks issuer, audience (the bot app ID), signature against the tenant's JWKS and maps to the person. The result is the same as 5.1.

### 5.3 Agent runtime starts and acts

```mermaid
sequenceDiagram
  participant R as Agent runtime
  participant K02 as K02 token service
  participant K04 as K04 registry
  participant K13 as K13
  participant K18 as K18
  R->>R: generate key pair (ML-DSA-65) in memory
  R->>K02: POST /v1/runtimes (deployment, public JWK), mTLS as deployment workload
  K02->>K02: definition active, owner and responsible active, reviews not overdue
  K02->>K04: deployment admitted?
  K02->>K13: k02.runtime.started
  K02-->>R: runtime id, expires
  R->>K02: /token: token exchange, subject_token = delegation reference, actor_token = JWT signed by runtime key, DPoP
  K02->>K02: checks 1-9 (below)
  K02->>K13: k02.token.exchange
  K02->>K18: sign
  K02-->>R: access token (≤ 2 min, aud, scope, del, cnf)
```

**Checks at every agent exchange** (any failure → uniform `invalid_grant`, reason only in K13):

1. Actor token signed by a known, running runtime's key; `jti` not seen; `iat` ≤ 60 s.
2. Runtime not expired, deployment admitted (K04, cached ≤ 60 s).
3. Agent definition `active`; `revoked_before` not after token time.
4. Owner and responsible person `active`; qualification and oversight reviews not overdue.
5. Delegation exists, not revoked, `valid_from ≤ now < expires`, not past `review_due` by more than the grace period (default 0).
6. Delegator `active`, `revoked_before` respected.
7. Requested scope ⊆ delegation scope (and ⊆ task grant, if given) ⊆ agent's allowed scopes.
8. Requested audience allowed for the scope; area in delegator's and agent's areas.
9. K13 accepts the entry (I-03); otherwise `503` halted.

For `interactive` delegations the `subject_token` is the person's current access token (from K01) instead of a delegation reference; the delegation is still required and named in `del`. This ensures an agent never acts for a person who has signed out or was deprovisioned within the last 2 minutes.

### 5.4 Narrowing and intermediaries (MCP, tools)

A holder exchanges its token for one with another audience or narrower scope: `subject_token` = own token, `audience` = target, `scope` ⊆ current. If the requester is an intermediary (e.g. an MCP server in front of tools), it adds its own `actor_token`; K02 makes the intermediary the outer `act`, moves the previous actor into the nested `act`, and refuses a third level. The lifetime is the minimum of 5 min and the input's remaining lifetime. The `del` claim is carried unchanged; a new delegation is never created by exchange (I-06).

### 5.5 Delegation lifecycle

- **Create:** only the person who delegates, for themselves and to the agent that acts for them, authenticated directly (not via an agent token), through K01 or the API. Scope ⊆ agent's allowed scopes; autonomy ≤ ceiling; reason mandatory. The person's own confirmation is sufficient; no second person is involved. Other kinds of delegation (on behalf of someone else, by an administrator, agent to agent) do not exist.
- **Review:** at `review_due` the delegator is asked through K01 to confirm; without confirmation the delegation stops working (no silent extension).
- **Revoke:** by the delegator, the responsible person, an admin of the area, K17 (erasure) or automatically when the delegator is deprovisioned. Revocation is immediate for new exchanges; existing tokens run out within 2 min, or at once via the revocation list (6.4).

### 5.6 Upstream tokens for Graph On-Behalf-Of (ADR-0015)

1. At sign-in, K02 requests from Entra ID an access token for its own API (scope `api://<k02-app>/user_impersonation`) plus refresh token.
2. Refresh token and current token are encrypted with the person's ring `k02.upstream/<pseudonym>` in K18 and stored in `upstream_token`.
3. K09 (and K11 in stage 2) call `POST /v1/upstream-tokens/assertions` with the person's access token (`sub` = person, `aud` = k02) and their own mTLS identity. K02 releases the user assertion only if the caller is K09 or K11, the `sub` matches and the purpose is allowed. K09 then performs OBO towards Graph itself, so Graph scopes stay in K09.
4. On deprovisioning or erasure the row is deleted and the ring destroyed (destruction certificate from K18).
5. **Refresh fails** (refresh token expired or revoked, consent withdrawn, sign-in frequency of a conditional access policy): the row becomes `reauth_required` and the assertion endpoint answers `403 k02.forbidden.reauth_required`. K01 asks the person to sign in again and notifies them; K06 pauses their triggers that need On-Behalf-Of (reason `sign_in_required`); K09 counts the live source as not answered (`partial`). No caller ever falls back to its own credentials for a source or action that needs the user context.
6. **Handling:** callers keep the assertion and the On-Behalf-Of token in memory for one request only; they never store, log, put them in prompts, model context, evidence or anything an agent can see.

Other IDMs (Google) use the equivalent mechanism or are served by K09's service connector without user binding; see L02-5.

---

## 6. Provisioning and revocation

### 6.1 SCIM server

- Endpoints `/scim/v2/Users`, `/Groups`, `/ServiceProviderConfig`, `/Schemas`, `/ResourceTypes`; PATCH, filter `eq` on `userName` and `externalId`; no bulk in stage 1.
- Authentication: one bearer secret per IDM connection, stored in K18 (`k02.scim/<connection>`), rotated every 90 days; IP allowlist optional.
- Mapping: `externalId` → `idm_subject`; `active=false` → `suspended`; DELETE → `deprovisioned`. Area comes from a group mapping (`group → area`) configured per installation.
- Extension `urn:mycelvion:params:scim:schemas:extension:1.0:User` is read-only (pseudonym, areas).

### 6.2 Just-in-time provisioning

If an IDM does not support SCIM (or as a supplement), a person who signs in and is in an allowed group is created on the fly. Groups are taken from the token's `groups` claim or read via the IDM's API. JIT never re-activates a `deprovisioned` person; that requires SCIM or an admin.

### 6.3 Reconciler

Every 15 minutes (configurable 5–60) the reconciler lists users and group memberships at the IDM (Microsoft Graph delta query, Google Admin SDK, SCIM GET at the IDM if offered) and corrects differences. Each correction is a K13 entry `k02.reconcile` and an event. If the IDM is unreachable for more than 1 h, K02 reports `degraded` to K15; tokens keep working (the IDM stays authoritative, but outages must not stop the platform). An admin can switch the installation to "strict", in which case unreachable reconciliation for more than 4 h suspends new agent exchanges.

### 6.4 Cut-off and revocation list

- Deprovisioning, suspension, erasure, agent suspension, delegation revocation and runtime kill set `revoked_before = now` on the affected identity or revoke the delegation.
- K02 publishes a **revocation list** (`GET /v1/revocations?since=`) and the event `k02.revocation`. Verifiers poll every 10 s or consume the event; entries live as long as the longest token (5 min) plus skew, then drop out.
- The K14 kill switch for an agent or an area revokes all its runtimes at once.
- On K18 emergency rotation of `k02.access-token`, all tokens signed with the old key become invalid with the JWKS update.

---

## 7. Operations

### 7.1 Deployment

| Deployment | Instances | Notes |
|---|---|---|
| `k02-token` | ≥ 2 (standard 3) | Stateless; HPA on CPU and p95 latency |
| `k02-directory` | 2 | SCIM, API, federation |
| `k02-reconciler` | 1 (leader election) | |

Performance target: token exchange p95 ≤ 30 ms without K18 latency, ≤ 60 ms with; 500 exchanges/s per instance (small profile: 50/s). Directory lookups are cached per instance for ≤ 10 s; revocations invalidate the cache immediately via PostgreSQL `LISTEN/NOTIFY`.

### 7.2 Evidence and events (outbox)

Every change and every token exchange writes its K13 entry **before** the response (I-03). Directory changes use an outbox table in the same transaction; a sender writes to K13 and then publishes the event. If K13 is unavailable, exchanges fail with `503 k02.halted.evidence`; sign-ins too. SCIM writes are accepted and queued for at most 5 minutes, because refusing them would lose revocations from the IDM; revocations take effect locally at once.

### 7.3 Configuration

Per installation (GitOps, ADR-0017): IDM connections, group → area mapping, autonomy policies per area, lifetimes (only lower than the defaults), review intervals, reconciliation interval and mode, allowed audiences per scope.

---

## 8. Failure cases

| Failure | Effect | Behaviour |
|---|---|---|
| IDM down | No new sign-ins | Existing sessions run until expiry; agents with standing delegations continue; K15 alert |
| SCIM push lost | Revocation late | Reconciler within 15 min; IDM-side alert on failed push |
| K18 unreachable | No signing | Exchanges fail `503 k02.unavailable.signing`; no local fallback key |
| K13 unreachable | No proof | Exchanges and sign-ins halt (I-03); SCIM queued ≤ 5 min |
| K04 unreachable | Admission unknown | Cached decision ≤ 60 s, then refuse new runtimes |
| Database primary lost | Brief write gap | CloudNativePG failover < 30 s; token service reads from replica for lookups, revocations via NOTIFY resume |
| Clock skew | Token rejections | NTP monitoring by K15; skew tolerance 30 s |

---

## 9. Security

- **Threats addressed:** stolen agent token (DPoP + 2 min), replay (jti store), confused deputy (one audience, `act` chain, scope only narrows), privilege escalation via delegation (only people delegate, scope subset of agent's allowed scopes), long-lived access after leaving (cut-off, reconciliation), token forgery (no key in K02, K18 HSM).
- **Uniform errors:** token endpoint returns RFC 6749 errors without reason detail; API returns `k02.forbidden.denied`; reason in K13 (I-21 style).
- **Personal data:** names and e-mails only in K02, encrypted; tokens and events carry pseudonyms only; logs never contain tokens (only `jti`).
- **Admin access:** admin roles come from IDM groups per area; no global super-admin; break-glass via K14 with four eyes and K13 entry.
- **Supply chain:** dependencies pinned, SBOM, cosign (ADR-0017).

---

## 10. Tests

| Level | Content |
|---|---|
| Unit | Scope subset, `act` nesting limit, lifetime minimum, cut-off comparison, pseudonym generation |
| Contract | OpenAPI and token schema against the implementation; SCIM compliance suite; OpenID conformance suite for the provider (basic, PKCE) |
| Integration | Entra ID test tenant, Keycloak as bundled IDM, Google Workspace; token exchange with DPoP end to end; K18 and K13 in the loop |
| Negative | Each check 1–9 in 5.3 individually; agent-to-agent delegation; third `act` level; two audiences; revoked delegator; overdue review |
| Load | 500 exchanges/s per instance, p95 targets |
| Chaos | K13, K18, IDM and database failures per section 8 |

---

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L02-1 | O-03 linkage of person identities across areas | One pseudonym per person, areas as attribute; revisit if a customer needs unlinkable personas |
| L02-2 | Keycloak facts (standard token exchange since 26.2, DPoP since 26.4, native SCIM) | Check against current Keycloak docs before the bundled-IDM package is built |
| L02-3 | ~~Four-eyes rule for standing delegations~~ | Decided 14 Dec 2026: no second person; only the delegating person confirms for themselves and their agent |
| L02-4 | SCIM library or own layer | Evaluate `elimity-com/scim` against the compliance suite; fall back to own layer |
| L02-5 | Upstream tokens for IDMs other than Entra ID | Stage 1: Entra ID only; Google via domain-wide service account in K09, reviewed separately |
| L02-6 | Transaction Tokens (IETF draft) for internal propagation | Watch; adopt when it becomes an RFC, mapping `act` and `del` |
