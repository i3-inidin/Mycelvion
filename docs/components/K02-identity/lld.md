# K02 Identity: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.30 (what does not wait while the key of the names is halted 8, whom a push takes over 6.1, erasures after a restore 3.7; draft 0.29: tokens by a key that is not known yet, 4.3 and 6.4; draft 0.28: K12 asks for facts 3.5; the token endpoint says where a halt began 9; what a halt ends 7.4; how long somebody goes on 6.4, L02-17 and L02-18; a database that says nothing any more 8; who belongs to a group 3.6, requests of people 3.7; agents and reviews built, connections to the database 7.1, deviations 12; tables of agents 3.2, whoever exchanges for an agent 5.4, changes that people make 7.2, rules for agents 7.3, administrators 9; agents, delegations and runtimes moved to part 5; facts for decisions about agents 3.5; roles by groups 3.4; descriptions of the units 7.1; findings for K21 7.2; reconciler as built 6.3, who keeps a person 6.2, how long a cut-off takes 6.4; SCIM as built 6.1, choice of the unit 7.1; people behind the IDs of a source 3.1, user context of a person without an agent 5.6; sessions, part 4, 4; way of a sign-in, part 4, 3; allowed groups 6.2; connection to the IDM built, part 4; tokens of components built: claims 4.1, checks 5.4, signature before entry 7.2, services 7.3; directory built: names 3.1, tables 3.2, areas 3.3, cut-off list 6.4, units 7.1, outbox 7.2, configuration 7.3, halts 7.4, deviations 12; crossings without K20 in 5.6, ADR-0033; external parties and partners; manager fact, ADR-0026; service accounts, part 3; personal instances, owner reassignment 6.5, area moves 3.3) |
| **Part 2** | [lld-task-plans.md](lld-task-plans.md): mandates, task plans, step tokens, standing orders, order keys |
| **Part 3** | [lld-service-accounts.md](lld-service-accounts.md): service accounts for organisational agents (ADR-0025) |
| **Part 4** | [lld-sign-in.md](lld-sign-in.md): connection to the customer's IDM, what its administrator sets up, the way of a sign-in |
| **Part 5** | [lld-agents.md](lld-agents.md): agents, delegations, runtimes, the checks at every exchange for an agent |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k02-identity.openapi.yaml`](../../../contracts/k02-identity.openapi.yaml), [`k02-identity.plans.yaml`](../../../contracts/k02-identity.plans.yaml), [`k02-identity.groups.yaml`](../../../contracts/k02-identity.groups.yaml), [`k02-identity.data-requests.yaml`](../../../contracts/k02-identity.data-requests.yaml), [`k02-access-token.schema.yaml`](../../../contracts/k02-access-token.schema.yaml), [`k02-events.asyncapi.yaml`](../../../contracts/k02-events.asyncapi.yaml), [`k02-errors.yaml`](../../../contracts/k02-errors.yaml), [`k02-configuration.schema.yaml`](../../../contracts/k02-configuration.schema.yaml), [`k02-scim.openapi.yaml`](../../../contracts/k02-scim.openapi.yaml); evidence types `k02.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  IDM[Customer IDM<br/>Entra ID, Google, Keycloak, ...<br/>AD/LDAP via Keycloak] -- OIDC / SAML sign-in, pinned channel --> F[Federation<br/>OIDC/SAML client]
  IDM -- SCIM 2.0 push --> S[SCIM server]
  K01[K01 access] -- authorization code + PKCE --> P[OIDC provider<br/>and token service]
  R[Agent runtimes] -- token exchange, DPoP --> P
  F --> D[(Directory<br/>PostgreSQL)]
  S --> D
  A[Agent, delegation, plan<br/>and order API] --> D
  P --> D
  P -->|sign| K18[K18 key service]
  SS[Session store<br/>in memory] --> P
  P & S & A -->|entries| K13[K13 evidence chain]
  REC[Reconciler<br/>every 15 min] --> IDM
  REC --> D
  D --> EV[Events<br/>k02.events.v1]
  K22[K22 certificates] -.->|mTLS identity of every caller| P
```

| Building block | Task | Technology |
|---|---|---|
| OIDC provider and token service | Sign-in for K01, discovery, JWKS proxy, token endpoint with token exchange (RFC 8693), DPoP checks | Go; standard library and [`go-jose-pq`](../../../libs/go-jose-pq/README.md) for JOSE (ADR-0041) |
| Federation | OIDC and SAML client to the customer's IDM ([part 4](lld-sign-in.md)); just-in-time provisioning | Go; standard library and `go-jose-pq` for OIDC; `crewjam/saml` (BSD-2-Clause) as candidate for SAML |
| SCIM server | Users and groups from the IDM (RFC 7643/7644) | Go; own thin layer over the standard library (L02-4) |
| Agent, delegation, plan and order API | Definitions, deployments, runtimes, delegations, task grants, task plans, standing orders, order keys, oversight reviews ([part 2](lld-task-plans.md)) | Go; OpenAPI `k02.identity.v1` |
| Directory | Persistent state | PostgreSQL 16+ (CloudNativePG), shared cluster with its own database |
| Session store | Holds the person's IDM session token **in memory, for the session only**, to release a user assertion for one plan step of an interactive run (5.6); never written to disk, never a refresh token | Go; per `k02-token` instance, replicated only by re-sign-in |
| Reconciler | Compares the directory with the IDM, catches missed SCIM calls | Go; Microsoft Graph, Google Admin SDK, SCIM GET |

All building blocks ship as **one Go binary** with three deployments (`k02-token`, `k02-directory`, `k02-reconciler`), so the hot path (token exchange) scales independently. Library versions are fixed at implementation and checked against current releases; the names above are candidates.

**Callers** are recognised by their K22 certificate (ADR-0021). K02 checks the IDM's sign-in and records; it has K18 sign tokens for other components and never needs a token of its own to reach K18 or K13 (I-23).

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
| Person | `p-` + 26 characters Crockford base32 of a random 128-bit value | `p-01jx7k3m9q2w5e8r1t4y6v0h3n` |
| Agent definition | `a-` + same | `a-…` |
| Service identity (component, connector) | `s-` + component or service name | `s-k09`, `s-k09-sharepoint` |
| Service account (organisational agent, [part 3](lld-service-accounts.md)) | `sa-` + 26 characters | `sa-…` |
| External party (one conversation with a front agent, ADR-0027) | `x-` + 26 characters | `x-…` |

Pseudonyms are random, never derived from names or IDM IDs, and never reused. A person is mapped by the IDM's **immutable subject** only: Entra ID `oid` with `tid`, Google `sub`, generic OIDC `sub` only where the provider documents it as immutable, AD `objectGUID`, LDAP `entryUUID` (both through Keycloak, 6.2). E-mail, UPN and DN are never the key; a changed subject is a new person, so a reassigned address cannot inherit someone's delegations. The mapping to real names lives only in K02's directory. Display name, user name and e-mail are one document, sealed with a data key of `k02.data` that only this person has; K18 wraps the key, and the database holds it only wrapped. A keyed fingerprint beside them shows whether they have changed, so that a comparison (6.3) opens nobody's names. Of a person whom K17 has had erased only the pseudonym stays, as a tombstone (3.7), so that evidence entries remain verifiable.

**People a source names.** The rights that a connector of K09 reads name people by their ID at the IDM. K09 asks `POST /v1/people/lookups` for their pseudonyms, with its certificate and the purpose `system.ingest`, and names the IDM connection. K02 answers only for people it knows and has not erased; somebody missing becomes no reader. K09 is the only consumer, because the answer ties an external ID to a pseudonym.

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
  DELEGATION ||--o{ TASK_GRANT : "one per mandate"
  TASK_GRANT ||--o{ TASK_PLAN : has
  PERSON ||--o{ STANDING_ORDER : signs
  PERSON ||--o| ORDER_KEY : has
  AGENT_DEFINITION ||--o{ OVERSIGHT_REVIEW : has
  AGENT_DEFINITION ||--o{ REASSIGNMENT : has
```

| Table | Main fields | Notes |
|---|---|---|
| `person` | pseudonym, issuer and subject at the IDM (immutable claim per IDM type, unique pair), names (sealed, 3.1), areas[], manager (pseudonym, ADR-0026), state `active / suspended / deprovisioned / erased`, source `scim / jit / reconcile`, `revoked_before`, version, created, updated | `revoked_before` is the cut-off: tokens with `auth_time` or `iat` before it are invalid. The version keeps two changes at the same time from overwriting each other |
| `group` | id, idm_id, display_name, area | Groups only ever belong to one area |
| `membership` | person, group (the IDM's immutable identifier), source `scim / jit / reconcile` | |
| `revocation` | kind, id, `revoked_before`, recorded | The latest cut-off of everything that was ever cut off, for the list in 6.4 |
| `comparison` | issuer, due, compared, failed, notice | When the reconciler compares an IDM next, and how it went last (6.3) |
| `missing_group` | issuer, group_id, since, told | Groups of the configuration that the IDM does not have, and whether K21 has heard of it (6.3) |
| `service_account`, `service_account_user` | see [part 3](lld-service-accounts.md) | Organisational agents (ADR-0025) |
| `external_party` | pseudonym, conversation, channel, level `E0 / E1 / E2`, reference_enc, domain, partner, expires | One conversation only, deleted at expiry ([K01 part 2](../K01-access/lld-external.md)) |
| `registered_partner` | id, name, area, reference, domain, key (certificate thumbprint or JWK), scope[], contact_owner, approved_by[2], state, expires | Registered with four eyes; key rotation and revocation like clients |
| `agent_definition` | pseudonym, name, owner (person), responsible (person), area, service_account, autonomy_ceiling `assist / supervised / unattended`, max_runtime, allowed_scopes[], admission_ref (K04), qualification_review_due, oversight_review_due, state `draft / active / suspended / retired`, orphaned_since, revision | Owner and responsible person are mandatory and may be the same person ([part 5](lld-agents.md), 4) |
| `reassignment` | id, agent, owner, responsible, reason, proposed_by, decided_by, state `proposed / confirmed / rejected / expired`, expires | At most one per agent is open (part 5, 1) |
| `deployment` | id, agent, manifest_hash (only if it stays with one version of K04), sandbox_class (K06 template, which pins the image), environment, person (personal instance), handle, listed, withdrawn | One definition, several deployments (e.g. test and production); a definition admitted as `personal` has one production deployment per person who activated it (K01 LLD 2.7) |
| `runtime` | id, deployment, component that registered it, manifest_hash it runs, public_jwk_thumbprint, started, expires, state `running / stopped / killed / expired` | Ephemeral key per runtime; at most `max_runtime` |
| `delegation` | id, delegator (person or service account), agent, area, scopes[] (`<mode>:<resource>`, modes `read / write / change / delete / disclose`, ADR-0022), reason (code + short text), task_ref, mode `once / interactive / standing`, autonomy `assist / supervised / unattended` ≤ ceiling, valid_from, expires, review_due, sign_in_hash, sign_in_time, acr, revoked_at, revoked_reason | Standing delegations at most 90 days, review every 30 days (configurable lower; class B IDMs at most 7 days, 6.3). `once` closes with its single task grant. `sign_in_hash` is the hash of the fresh IDM sign-in that created or last confirmed it; states in part 5, 2 |
| `task_grant`, `task_plan`, `plan_step`, `step_token_issued`, `standing_order`, `order_key` | see [part 2](lld-task-plans.md), section 2 | ADR-0020 |
| `oversight_review` | id, agent, reviewer, kind `qualification / oversight`, result `passed / conditions / failed`, next_due, time, evidence_ref | EU AI Act Art. 14 and 26 support |
| `jti_seen` | jti, expires | Replay protection for proofs and actor tokens, kept until expiry |

Services have no table. A component is known by its certificate; which one may act on its own account, for what and in which areas, is in the configuration (7.3), so that such a right needs a reviewed change.

All writes to `person.state`, `delegation`, `task_grant`, `task_plan`, `standing_order`, `order_key`, `runtime` and `oversight_review` produce a K13 entry in the same transaction boundary (outbox pattern, see 7.2).

### 3.3 Areas

Every person, group, agent and service has one or more **areas** (I-15). A token carries **exactly one** area. A person in two areas gets two tokens when needed; a delegation is always in the agent's single area. Agent definitions belong to exactly one area.

The configuration (7.3) names the areas. With one area, the normal case, everybody belongs to it. With several, the IDM's groups decide: a person belongs to the areas of all their mapped groups, and somebody without a mapped group has no area and cannot sign in.

**Moving between areas.** When the group-to-area mapping removes a person from an area (a mover), K02 treats it like a cut-off for that area only: delegations, standing orders and inbound orders of the person in the left area are revoked (`revoked_before` for the area, reason `area_change`), running sessions there end within the token lifetime, and K01 tells the person what ended. Conversations stay readable for the person only as long as K17's retention for the area allows; personal memory (K12) belongs to the person and moves with them. Agents the person owns or is responsible for in the left area go through [part 5](lld-agents.md), 1.

### 3.4 Roles

The rules of K03 know people by the groups in their facts, and some of these groups are roles of the platform, such as `policy-admins`. An IDM seldom has a group with just this identifier. So the configuration can say, per connection, which group has which role, and with several areas also where. `getFacts` answers:

- `roles`: every role of the person with its area, as far as the person belongs to that area;
- `groups`: the identifiers of their groups, and the names of the roles that hold in **every** area of the person. With one area, the normal case, these are all their roles, and a rule needs nothing else.

With several areas, K03 adds the roles that hold in the area of the token.

A role that the configuration gives comes from nowhere else: a group that is only called like it does not count any more, because at some IDMs people may name groups. Without such an entry, a group whose identifier is the name of the role has it.

### 3.5 Facts for decisions

A token says who asks and what they name. `getFacts` says whether all of it still holds, so that K03 decides from facts and not from claims (K03 LLD 3.1). The answer has pseudonyms, groups and states, but no names, no reasons in words and no proof of a sign-in. K10, K12, K16 and K17 ask about people; what is about agents is for K03 alone. K12 asks with the purpose `system.deletions`, once a week about everybody with a personal store, and right before it destroys the store of somebody who has left (K12 LLD 3.6): `state` says whether they are still gone, and `revoked_before` since when.

| K03 asks about | Naming | Gets besides state, areas and groups |
|---|---|---|
| A person | | Roles (3.4), manager |
| A service account ([part 3](lld-service-accounts.md)) | | `account`: owner, deputy, the group of its users, whether its agent talks to outsiders |
| An agent | Its instance (`act.rt`) | `agent`: autonomy ceiling, what blocks it, its entry in the registry, its service account. `runtime`: hash of the manifest it runs with, environment, the person of a personal instance |
| What an agent does for the principal | Delegation (`del`) and step (`stp`) | `delegation`: agent, area, scopes, mode, autonomy, state. `step`: the step as it was planned, and whether it is open |
| An outside requester (ADR-0027) | Requester (`req`) | `requester`: level, channel, reference, domain |

- **What does not belong together is missing.** The delegation of somebody else, a step under another delegation, the instance of another agent and what does not exist look the same: they are not in the answer.
- **Blocked** is an agent that check 4 of [part 5](lld-agents.md), 3 stops: `responsible_inactive` when the grace period (part 5, 1) is over, `review_overdue` for one of its two reviews. Its state stays `active`, because it goes on as soon as the cause is gone.
- **Open** is a step whose plan is neither closed nor past its deadline, for which a token was issued, and whose end K02 does not know yet. Before K02 signs a plan it asks K03 about every step ([part 2](lld-task-plans.md), 4). No step exists then, so K03 does not ask back for one.
- The group of the users of a service account stands among the groups of these people, so that a rule can compare the two.
- An answer may be used for ten seconds. An event about a person or a cut-off ends that sooner.

### 3.6 Who belongs to a group

Some messages and tasks are for everybody in a group, such as an approval in a workflow (K07 LLD 5.1) or a message about an incident to the administrators of an area. `listGroupMembers` names these people by pseudonym, for one area and at most 500 at a time.

| Unit | Purpose | For |
|---|---|---|
| `k07` | `system.group-members` | Messages and tasks of a workflow, after K03 has decided about the person who started it |
| `k01` | `system.messages` | Its own messages to the people who have a role |

- The name of the group is one of those in the facts (3.5): the identifier at the IDM, or a role. A role that the configuration gives (3.4) counts only in its area, and only over the groups that it names.
- Only active people are in the list. A role can have nobody; the list is empty then. A group in which K02 knows nobody of the area is not found, because K02 does not know which other groups there are.
- Every other unit and every other purpose is refused, also the units of K01 that face the outside. K02 cannot see whether K01 asks about anything else than a role, and it writes no entry, as with the other facts.

### 3.7 Requests of people

K02 is a holder of personal data (`k17.holders.v1`). The unit `k02-token` hears of every request of a person from K17 and confirms it; what all holders do alike is in [`go-privacy`](../../../libs/go-privacy/README.md).

| Request | What K02 does |
|---|---|
| Access | K17 fetches with `exportPerson`: the directory entry with the opened names, the sessions, and the agents that the person answers for or has reviewed, with their own reviews. Only somebody erased gets nothing; who has left still gets their entry |
| Erasure | One transaction: names, their key and everything that finds or compares them, the subject at the IDM, groups, areas, sessions, answers remembered for repeated requests, and the mention as manager of others are gone. The state is `erased`, and a cut-off ends all tokens (6.4) |
| Rectification, objection | K02 leaves it to the controller: names, groups and the manager are corrected at the organisation's IDM, and K02 takes them over |

- **Proof.** An erasure counts only with its entry `k02.person` (change `erased`, source `k17`), after the entries of everything that has happened to the person before. Without K13 the person stays as they are, and K02 tries again. The others then hear `k02.person.deprovisioned` with `erased`, and the cut-off.
- **The tombstone.** Agents and reviews go on naming the pseudonym, because they prove who has decided. An agent of somebody who was erased is blocked like that of anybody who has left (3.5).
- **Still at the IDM.** K02 does not know any more whom it has erased. If the IDM still names this person with a push, a listing or a sign-in, they come in as somebody new with another pseudonym. Whoever is not to come back has to be removed at the IDM first.
- **Backups.** The wrapped key of the names is in the same database as the names. A backup from before the erasure therefore still has both, until it expires; after a restore K02 asks K17 for the erasures that it has confirmed and carries them out again ([K17 LLD](../K17-codetermination-privacy/lld.md), 3.6). Until that is done, K02 works and its health report says so.
- K02 is ready without K17, which needs the tokens of K02 first (I-23). Requests wait.

---

## 4. Access token

### 4.1 Format

JWT per RFC 9068 (`typ: at+jwt`), signed ML-DSA-65 (RFC 9964, `alg: ML-DSA-65`) via K18 key `k02.access-token` (header `kid` = KeyRef). An access token is about 5 KB; the interface catalogue (section 3) sets header limits accordingly. Verifiers accept only `ML-DSA-65` for this token type (guideline 7.6). Tokens that an external system must verify are signed with `k02.external-token` (ES256), a registered exception listed in the CBOM; they are never accepted by Mycelvion components. Schema: [`k02-access-token.schema.yaml`](../../../contracts/k02-access-token.schema.yaml).

```json
{
  "iss": "https://id.customer-a.mycelvion.example",
  "sub": "p-01jx7k3m9q2w5e8r1t4y6v0h3n",
  "act": { "sub": "a-01jx7m2c4v6b8n0m1k3j5h7g9f", "rt": "0193c9a2-…" },
  "aud": "k09",
  "scope": "read:knowledge",
  "area": "sales",
  "del": "0193c9a1-…",
  "aut": "supervised",
  "stp": { "pln": "0193c9a4-…", "n": 2, "att": 1, "tgt": "k09:sharepoint/site-17" },
  "cnf": { "jkt": "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I" },
  "client_id": "s-k01",
  "auth_time": 1797253200,
  "iat": 1797253262,
  "exp": 1797253292,
  "jti": "0193c9a3-…"
}
```

| Claim | Meaning | Rule |
|---|---|---|
| `sub` | Principal (person pseudonym) or, for background jobs, a service | Always set (I-01) |
| `act` | Current actor per RFC 8693 4.1: the agent (`sub` = agent pseudonym, `rt` = runtime id). If an intermediary (MCP server, tool gateway) exchanges the token, it becomes the outer `act` and the agent moves into a nested `act` | Never deeper than two levels; no `act` for a person acting directly |
| `aud` | Exactly one component (`k03`, `k09`, …) | Arrays are rejected by verifiers |
| `scope` | Space-separated `<mode>:<resource>` (ADR-0022) | Only ever narrower than the input (subset) |
| `area` | One area | Must be in the person's and the agent's areas |
| `del` | Delegation id | Mandatory whenever an agent appears in the `act` chain |
| `aut` | Effective autonomy: the lowest of delegation, agent, area and admission ([part 5](lld-agents.md), 4) | K03 and K11 read it |
| `stp` | Plan step: plan id, step number, attempt (1, or 2 for the one retry), target | Mandatory whenever an agent appears in the `act` chain; the receiving crossing consumes the `jti` once ([part 2](lld-task-plans.md), 4) |
| `cnf.jkt` | DPoP key thumbprint (RFC 9449, RFC 7638) | Mandatory; the key of whoever holds the token: a runtime, an intermediary, an instance of a component |
| `client_id` | The component that asked for the token: `s-` + the name in its certificate | Always set |
| `auth_time` | Time of the person's sign-in | Compared with `revoked_before` |

### 4.2 Lifetimes

| Token holder | Lifetime | Refresh |
|---|---|---|
| Person via K01 (internal) | 5 min, not beyond the session | K01 exchanges again with its session ([part 4](lld-sign-in.md), 4); session up to 8 h, idle 30 min (configurable) |
| Agent runtime (step token) | The step's estimate, at most 30 s for reads and 180 s for model calls, writes and assistant steps; never beyond the plan's deadline, the task grant or the delegation; **single use** | None; the next step needs its own token |
| Intermediary (MCP, tool) | ≤ 5 min and ≤ remaining lifetime of the input token | None |
| Service (component) for background jobs | 5 min | Via client credentials with mTLS (RFC 8705), only for components that the configuration lists (7.3) |

### 4.3 Verification by components

Components verify **offline**: caller's K22 certificate (mTLS), signature against the JWKS (`/v1/jwks`, cached ≤ 5 min, and read again before a token by an unknown key is refused; served from K18's `k18.verification-keys.v1`, never from an older answer. This address and `/v1/client-keys` are open, so anybody can cause reads at K18, but at most ten per second, instance and purpose), `aud` equals the own component, `exp` with ≤ 30 s clock skew, DPoP proof (method, URL, `ath`, `jti`, `iat` ≤ 60 s), and `iat ≥ revoked_before` from the revocation list (see 6.4). Crossings also consume a step token's `jti` once and check that the request matches the step ([part 2](lld-task-plans.md), 4). Shared libraries do this in every component; for Go they are [`go-callctx`](../../../libs/go-callctx/README.md) and [`go-trust`](../../../libs/go-trust/README.md).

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
  K01->>K02: /par (code + PKCE, DPoP key of K01), then /authorize in the browser
  K02->>IDM: OIDC or SAML redirect
  IDM-->>K02: id_token / assertion
  K02->>K02: check issuer against the pinned connection, map immutable subject to person, check state, JIT if new and allowed
  K02->>K13: k02.sign-in
  K02-->>K01: code
  K01->>K02: /token (code, PKCE, DPoP)
  K02-->>K01: access token (aud k01) + id_token (pseudonym only)
```

What K02 checks at the IDM is in [part 4](lld-sign-in.md), 1, each step between the browser, K01 and K02 in 3. The id_token stands for the session (part 4, 4): K01 exchanges it for audience-specific tokens (`aud=k05`, …) until the session ends. K02 keeps the person's IDM session token in its session store in memory for the session only (5.6) and stores no refresh token (ADR-0020). Steps that change a delegation or sign a standing order need a sign-in at most 5 minutes old (`max_age=300`, `prompt=login`), with MFA where the IDM reports it (`acr`, `amr`).

### 5.2 Teams

Teams delivers an Entra ID token for the bot (SSO). K01 forwards it to K02 as `subject_token` (`urn:ietf:params:oauth:token-type:jwt`, issuer = the customer's Entra tenant). K02 checks issuer, audience (the bot app ID), signature against the tenant's JWKS and maps to the person. The result is the same as 5.1.

### 5.3 Agent runtime starts and acts

Moved to [part 5](lld-agents.md), 3, with the ten checks at every exchange for an agent.

### 5.4 Components: own account, exchange, intermediaries (MCP, tools)

For background work that no person is behind, a component gets a token of its own (client credentials) if the configuration lists it (7.3), with at most the scopes and in one of the areas that are listed there.

A holder that is not an agent exchanges its token for one with another audience or narrower scope (an agent's step token is never exchanged; it is consumed. The one exception is K05 deriving tokens under an assistant step it has consumed, [part 2](lld-task-plans.md), 4.1): `subject_token` = own token, `audience` = target, `scope` ⊆ current. If the requester is an intermediary (e.g. an MCP server in front of tools), it adds its own `actor_token`, unless its certificate says already who it is; K02 makes the intermediary the outer `act`, moves the previous actor into the nested `act`, and refuses a third level. The lifetime is the minimum of 5 min and the input's remaining lifetime. The `del` claim is carried unchanged; a new delegation is never created by exchange (I-06).

A component that only goes on with the work of a person is no intermediary: it hands in the token it was called with and does not become an actor. Subject, area and `auth_time` stay; `client_id` and `cnf` become its own.

**Checks.** The caller is the component in the certificate; without one the answer is `401 invalid_client`. Everything else that is wrong gives `400` with an error of OAuth that does not name the check. The reason is in K13 and in K02's log:

| Reason in `k02.token.exchange` | What is wrong | Error |
|---|---|---|
| `proof` | No proof of possession for this request, or one that was used before | `invalid_dpop_proof` |
| `not_built` | Something that K02 does not do yet (section 12) | `unsupported_grant_type` |
| `not_listed` | A token of its own for a component that the configuration does not list | `unauthorized_client` |
| `code` | The code of a sign-in was used before, has expired, or belongs to another request | `invalid_grant` |
| `session` | The session of the person has ended | `invalid_grant` |
| `subject_token` | The token is not from K02, is not made out to the caller, or has expired | `invalid_grant` |
| `revoked` | Something the token names was cut off (6.4) | `invalid_grant` |
| `agent` | An agent is in the actor chain, and the exchange is none of the cases in part 2, 4.1 and 4.4 | `invalid_grant` |
| `inactive` | The person is not active, or the component is no longer listed | `invalid_grant` |
| `area` | The subject does not belong to the area (any more), or the caller asks for another one than that of the token | `invalid_grant` |
| `scope` | The caller asks for more than the token or the configuration allows | `invalid_scope` |

A request that breaks the contract gives `invalid_request`. Scopes are compared entry by entry as they are written: an entry that only the meaning of a wider one covers is refused. Each instance remembers the proofs it has seen. Repeating one at another instance brings nothing: the request needs the certificate of the same component, and the new token would be bound to a key that the sender does not have.

### 5.5 Delegation lifecycle

Moved to [part 5](lld-agents.md), 2.

### 5.6 User context: session-bound On-Behalf-Of, no stored refresh token (ADR-0015, ADR-0020)

Agents hold approvals, never permissions; only the crossings (K09, K10, K11) hold credentials (I-22); guardians hold none (ADR-0033). The agent never sees a user token, an On-Behalf-Of token or a credential.

1. **Interactive runs.** At sign-in K02 obtains from Entra ID an access token for its own API (scope `api://<k02-app>/user_impersonation`) and keeps it in the session store, in memory, for the session only. No refresh token is requested for storage.
2. For one step of a signed plan, K09 or K11 calls `POST /v1/user-assertions` with the step token (`sub` = person) and its own K22 certificate. K02 releases the assertion only if the caller is K09 or K11, the step is open and its target needs the user context, and the person's session is live. A person who asks themself, e.g. through K05, has no plan: K09 then calls with the person's token alone, and the step falls away while the other conditions stay. A token that names an agent is never accepted without its step. The crossing performs OBO towards Graph itself and keeps assertion and OBO token in memory for that request only.
3. **Session ended** (sign-out, idle timeout, deprovisioning): `403 k02.forbidden.no_live_session`; the step fails and the agent reports to the person. No caller ever falls back to its own credentials for a step that needs the user context.
4. **Scheduled runs** never use On-Behalf-Of. They run on the person's signed standing order ([part 2](lld-task-plans.md), 6) and reach Microsoft 365 through the crossing's **application permission**, narrowed by the customer's administrator: Exchange Online RBAC for Applications with a management scope that contains only the mailboxes of people enrolled for standing orders (built by the customer from the IdP group "standing orders enabled", installation guide R-11; K02 refuses to activate a standing order whose signer is not in that group, and the reconciler reports drift between the group and the scope as a K21 finding), and `Sites.Selected` for SharePoint and OneDrive. Microsoft checks only that coarse scope; Mycelvion checks the person, the order, the plan step and the own-resources rule. Microsoft's audit shows the application, the person appears in K13.
5. Assertions and tokens are never stored, logged, put in prompts, model context, evidence or anything an agent can see.

Other IDMs and targets (Google Workspace) use the equivalent: domain-wide delegation narrowed per scope, or the target's own application permission; see L02-5.

---

## 6. Provisioning and revocation

### 6.1 SCIM server

Contract [`k02.scim.v1`](../../../contracts/k02-scim.openapi.yaml): `/scim/v2/Users`, `/Groups`, `/ServiceProviderConfig`, `/Schemas`, `/ResourceTypes`; PATCH; filter `eq` on `userName` and `externalId` of people, `externalId` and `displayName` of groups; no bulk in stage 1.

- **Authentication:** one bearer token per IDM connection, valid for at most 90 days. An administrator makes it from at least 256 random bits and gives it to the IDM; K02 has only its SHA-256, in the configuration (7.3), so nobody but the IDM holds it. Two may be valid at once while one takes the place of the other, and the health report says when the last one ends. The IDM reaches K02 through the outer door of K01 ([K01 LLD part 4](../K01-access/lld-edge.md), 5); an IP allowlist belongs in front of it.
- **People:** `externalId` → `idm_subject`, mandatory and never changed, because a changed subject is another person (3.1). `userName`, `displayName` and the primary address → names. `active=false` → `suspended`; DELETE → `deprovisioned`, and their groups end. K02 ignores and does not keep any other attribute; its answer shows what it has kept. The SCIM `id` of a person is the pseudonym.
- **Search:** names are in the database only in sealed form. A keyed index, under a data key of its own, finds a `userName`.
- **Known already:** somebody who came in with a sign-in is taken over. A PATCH without `active` does not take over somebody whom a listing has suspended (6.3), because the listing could not end that any more; their names count all the same. Somebody who has left comes back under the same pseudonym, without the groups they had. For somebody whom SCIM keeps already a second POST is refused (409): two people with the same `externalId` must never become one.
- **Groups:** by `externalId`, the IDM's immutable identifier, the same that a sign-in brings in its claims. The area comes from a group mapping (`group → area`) per installation. The configuration says whether the IDM pushes its groups; if it does not, every sign-in brings the groups of a person up to date, because nobody else would. A change with an unknown member has no effect at all. A deleted group ends all its memberships at once: here the IDM says so, while a listing (6.3) only does not mention it.
- **Initial load:** SCIM bulk (`/Bulk`, RFC 7644 3.7) is offered from stage 2; in stage 1 the first load of large tenants runs through the reconciler, which is not rate-limited by SCIM push cycles.
- Extension `urn:mycelvion:params:scim:schemas:extension:1.0:User` is read-only (pseudonym, areas).
- Reporting line (ADR-0026): the enterprise extension's `manager.value` (SCIM, RFC 7643 4.3), the SCIM `id` of the manager, is their pseudonym; the reconciler also reads Microsoft Graph `manager` or Google `relations`. A manager outside the installation is ignored.

### 6.2 Just-in-time provisioning

**IDM types.** K02 speaks OIDC and SAML only. Active Directory and plain LDAP connect through the **bundled Keycloak as broker** (LDAP user federation), which speaks OIDC to K02 and passes `objectGUID` or `entryUUID` as the immutable subject; K02 has no LDAP client of its own.

If an IDM does not support SCIM (or as a supplement), a person who signs in and is in an allowed group is created on the fly. The configuration names these groups per connection; without them a sign-in brings nobody new. Groups are taken from the token's `groups` claim or read via the IDM's API. As long as neither SCIM nor the reconciler keeps a person current, every sign-in does: it brings the groups up to date, and somebody who is in no allowed group any more cannot sign in. JIT never re-activates a `suspended` or `deprovisioned` person; that requires SCIM or the reconciler. No operation lets an administrator do it (L02-17).

**Who keeps a person** follows from who brought them and from the configuration. Whom SCIM has brought, SCIM keeps. With a listing (6.3), the first comparison takes over everybody else, and the reconciler keeps them. If `scim` or `listing` is taken out of the configuration, the sign-ins keep these people again. About somebody whom the reconciler keeps, a sign-in changes nothing: a new group has its effect with the next comparison.

### 6.3 Reconciler

**Capability classes per IDM connection.** Class **A** offers SCIM or a user listing (Entra ID, Google, Keycloak): K02 sees a leaver and the rules below apply. Class **B** offers sign-in only: standing delegations and standing orders are allowed only with a review that needs a fresh sign-in at most every 7 days, or are disabled per installation. The class is shown to the person when they delegate.

**What it reads.** The reconciler reads the directory of the IDM over SCIM 2.0 (RFC 7644), where the IDM is the server. It uses the pinned channel of the connection and a token that the IDM gives K02 for its signed statement ([part 4](lld-sign-in.md), 1 and 2). It never writes there. Every 15 minutes (configurable 5–60) it lists all people with their groups and brings the directory in line:

| At the IDM | In the directory |
|---|---|
| Active and in an allowed group (6.2) | Comes in, or comes back under the same pseudonym; names and groups as listed |
| Disabled, or in no allowed group any more | `suspended` |
| Not listed, and the IDM answers a question about this person with a clear no | `deprovisioned` |
| Not listed, but still there or without a clear answer; or listed without saying whether the account is active | Stays as it is; the comparison counts as `partial` |

- **With SCIM:** from somebody whom SCIM keeps, a listing only takes away, because an IDM can push that a person may not use the platform any more and still list them. Their groups come with the listing if the IDM does not push groups.
- **Nested groups:** SCIM from Entra ID provisions direct members only. The listing must therefore name the groups above a group as well (Keycloak does); K02 stores the effective membership.
- **Mapped groups** (allowed groups, group-to-area mapping, groups with a role, "standing orders enabled") are referenced by the IDM's immutable group object id, never by display name; a rename changes nothing. If a mapped group disappears at the IDM, its memberships are not removed silently: the comparison has the finding `mapped_group_missing`, K21 hears of it once (7.2), the health report names the group, and K02 keeps the last known state for 24 h, then removes it.
- **Not believed:** a listing without anybody, and one whose identifiers are not those of the sign-ins. Nothing changes then, and an administrator has to look at the connection. Nor does K02 start with a `listing` that has neither `allowed_groups` nor `scim` beside it, because that would take the platform from everybody.
- **Newer changes win:** whoever has changed since the IDM was asked stays as they are until the next comparison.
- **Evidence:** each correction is an entry `k02.person` with the source `reconcile` and an event, like every change of the directory (7.2). Each comparison is one entry `k02.reconcile` with the number of corrections, in the same run; of a series of failures only the first one has an entry. Every 100 corrections it waits until they are proven, so a sign-in never waits long behind it.
- **No answer:** nobody loses anything, because outages must not stop the platform. The next attempt follows after a minute. The health report says so from the first failure on, and K15 sees that there is a notice. An admin can switch the installation to "strict"; then no agent gets a token once the last comparison is more than 4 h ago.
- **Several instances** can run. The database has for each IDM when it is due, and whoever moves this time on makes the comparison. An instance that ends gives its comparison back; if one is killed, the next comparison follows an interval later.

### 6.4 Cut-off and revocation list

- Deprovisioning, suspension, erasure, agent suspension, delegation revocation and runtime kill set `revoked_before = now` on the affected identity or revoke the delegation.
- K02 publishes a **revocation list** (`GET /v1/revocations?since=`) and the event `k02.revocation`. Verifiers poll every 10 s or consume the event; entries live as long as the longest token (5 min) plus skew, then drop out.
- **One clock:** cut-offs and the times in tokens come from the clock of K02's database, whichever instance writes them. A cut-off lies one second after the change, because tokens carry whole seconds.
- **No gap:** an answer is complete up to its `until`, which lies 30 s behind that clock, longer than a change may take. What was recorded later comes with it and again with the next answer.
- **How long it takes** until no component takes a token any more of somebody who was disabled at the IDM: with a push, the poll of the list (10 s). Without one, at most the interval (15 min), the pause of the reconciler (5 s), the comparison itself and the poll. The stand measures both in every acceptance run (`stand check revocations`). Measured on 31 Dec 2026 with an interval of 5 min: with a push, the first question afterwards was refused; without one, 4 min 4 s, and 4 min 52 s right after a comparison (at most 5 min 15 s). Somebody signed out gets no new token at once; the token they had went on for 4 min 56 s (part 4, 4).
- The K14 kill switch for an agent, an area or the installation ends all its runtimes at once (7.4).
- On K18 emergency rotation of `k02.access-token`, all tokens signed with the old key become invalid when a component reads the keys again: within a minute, or five while K02 or K18 is silent. Tokens by the new key count at once (K18 LLD 4.7).

### 6.5 Owner or responsible person leaves

Moved to [part 5](lld-agents.md), 1.

---

## 7. Operations

### 7.1 Deployment

| Deployment | Name in its certificate | Answers | Instances |
|---|---|---|---|
| `k02-token` | `k02` | The contract `k02.identity.v1`: sign-in with the federation, tokens, keys, revocations, facts | ≥ 2 (standard 3), stateless, more with CPU load and p95 latency |
| `k02-directory` | `k02-directory` | SCIM (6.1) | 2 |
| `k02-reconciler` | `k02-reconciler` | Nothing; it asks the IDM | 1 or 2; one of them makes a comparison (6.3) |

Callers check the name `k02`, so they need one address for everything they ask K02. All three units share the directory's database and its outbox (7.2). `MYCELVION_K02_UNIT` names the unit an instance is: `token`, which it is without the setting, `directory` or `reconciler`. Each unit has a description of its own, `unit.json` and `unit.<part>.json` (contract `k18.unit.v1`).

`k02-token` also asks K03 about administrators and K04 about admissions ([part 5](lld-agents.md), 4), and carries out the requests of people that K17 sends (3.7). All three need tokens of K02 before they are ready, so K02 is ready without them (I-23); only what needs their answer halts. Such a question holds a connection to the database, and K03 asks K02 back about the person, which needs another one. So four of these changes run at a time in an instance, and it does not start with fewer than eight connections.

Performance target: token exchange p95 ≤ 30 ms without K18 latency, ≤ 60 ms with; 500 exchanges/s per instance (small profile: 50/s). Lookups go to the database by their key, so a revocation holds for the next request. Should the target need a cache, it is one of ≤ 10 s that drops an entry as soon as a revocation says so (PostgreSQL `LISTEN/NOTIFY`).

### 7.2 Evidence and events (outbox)

Every sign-in and every token exchange writes its K13 entry **before** the response (I-03). If K13 is unavailable, they fail with `503 k02.halted.evidence`; the token endpoint says `temporarily_unavailable` for every halt. A token is signed first, then recorded, and then given out: no entry speaks of a token that was never made, and no token leaves without its entry.

So does every change that a person or a component makes over the contract `k02.identity.v1`, such as a new delegation or the start of a runtime: its entry is written inside the transaction, just before the change takes effect, and without K13 nothing is changed (`503 k02.halted.evidence`).

Changes of the directory take effect at once and are proven afterwards, because refusing them would lose revocations from the IDM. The same goes for what follows from them or from a date, such as an agent that nobody answers for any more, or the end of a grant. They use an outbox table in the same transaction, and any unit of K02 empties it in two steps, each in order and repeated until it succeeds: the entry goes to K13; then its events, with the reference of the entry, go to the consumers. So no event reports a change that is not proven. The health report says since when something waits. SCIM writes are accepted while entries wait for at most 5 minutes; a sign-in waits until every earlier change is proven.

What needs a person goes to K21 as the event `k02.finding`: an orphaned agent with the end of its grace period, its reassignment or the end of the period ([part 5](lld-agents.md), 1), a changed trust anchor (8), a missing mapped group (6.3), a drift between the group for standing orders and the scope at Exchange (5.6), and a refused plan or step ([part 2](lld-task-plans.md), 4). It names the agent, the connection or the plan, never a person. K21 finds out who answers for the agent with `getAgent`, on its own account.

### 7.3 Configuration

Per installation (GitOps, ADR-0017): IDM connections, each with a **pinned channel** (issuer, discovery URL and trust anchor, the certificates of the IDM's authority, set by an administrator; [part 4](lld-sign-in.md), 1; a changed anchor needs an administrator action and is evidenced) and its capability class, allowed groups (6.2), hashes of the SCIM tokens and whether the IDM pushes its groups (6.1), group → area mapping, group → role mapping (3.4), the units of K01 over which people sign in, with their redirect addresses and scopes, the rules for agents per area ([part 5](lld-agents.md), 4), lifetimes (only lower than the defaults), where and how often the reconciler reads (6.3), allowed audiences per scope, and the components that may act on their own account, with their scopes and areas.

It is one JSON document (contract `k02.configuration.v1`) in the file that `MYCELVION_K02_CONFIGURATION_FILE` names. K02 does not start with a document that breaks the contract, that names an area nobody defined, that leaves open in which of several areas a role holds, or that maps a group to an area or lists a component twice. Without a connection or without a unit of K01 it runs, and nobody can sign in; so the platform can be installed before the IDM is connected.

### 7.4 Halts

K02 asks K14 for no halt state. An administrator must be able to sign in to end a halt, and every crossing checks halts itself. On the event `k14.halted` K02 ends the runtimes of the agents that the halt covers ([part 5](lld-agents.md), 3; built together with the runtimes). Tokens of people and components stay valid ([K14 LLD](../K14-kill-switch/lld.md) 3.6).

---

## 8. Failure cases

| Failure | Effect | Behaviour |
|---|---|---|
| IDM down | No new sign-ins, no new delegations or orders | Existing sessions run until expiry; standing orders keep firing (their signatures exist already); class B reviews that fall due are refused; K15 alert |
| IDM trust anchor changed unexpectedly | Possible interception | Sign-ins on that connection refused until an administrator confirms the new anchor; K21 finding |
| Person's session ends during an interactive plan | No user assertion | Step fails with `no_live_session`; the agent reports to the person (5.6) |
| SCIM push lost | Revocation late | Reconciler within 15 min; IDM-side alert on failed push |
| IDM does not tell the reconciler who is there | Without a push, revocation late | Nobody loses anything; notice from the first failure on, next attempt after a minute (6.3) |
| K18 unreachable | No signing | Exchanges fail `503 k02.halted.keys`; no local fallback key. New people cannot come in, because their names cannot be sealed |
| Key `k02.data` halted in K14 (scope `key`) | K18 neither seals nor opens names (`k18.halted.halt`) | **What takes the platform away does not wait.** A push with `active=false` suspends at once, with evidence, event and cut-off, and is answered with 503, so that the IDM pushes the rest again; that changes nothing twice. A listing cannot take this back, except for somebody whom SCIM did not keep yet and whom the IDM creates as inactive: K02 cannot take them over then, because the repeated POST would get 409. **Only a push brings the person back:** an IDM that takes its suspension for failed and is then changed back may send none; push the person again. A listing counts in everything but the names: state, groups and areas. The comparison is `partial`, and the health report says why. It fails, and suspends nobody, when none of the people who prove its identifiers (6.3, not believed) is listed: only their user names could show then whether it is true. A deletion needs no names. What gives waits: new people, people who come back over SCIM, new names. So does what the IDM reads over SCIM, because every answer has names. An IDM that looks somebody up before each push therefore gets no suspension through; without a listing it can only delete |
| K13 unreachable | No proof | Exchanges and sign-ins halt (I-03); SCIM queued ≤ 5 min |
| K04 unreachable | Admission unknown | Cached decision ≤ 60 s, then refuse new runtimes |
| Database lost | Nobody can be identified | K02 answers `503 k02.unavailable.provider` until the failover (< 30 s) has ended; its callers halt. A database that has vanished without a word costs a request at most 4 s, one that hangs at most 7 s when the request finds a free connection ([go-store](../../../libs/go-store/README.md), Operations) |
| Clock skew | Token rejections | NTP monitoring by K15; skew tolerance 30 s |

---

## 9. Security

- **Threats addressed:** stolen agent token (DPoP, single use per step, ≤ 30 s or 180 s), agent acting without a task (mandatory mandate, signed plan), standing access to a person's data (no stored refresh token; standing orders only for own resources), inherited delegations after an address is reassigned (immutable subject), delegation without real sign-in (fresh sign-in hash), rogue IDM endpoint (pinned channel), replay (jti store), confused deputy (one audience, `act` chain, scope only narrows), privilege escalation via delegation (only people delegate, scope subset of agent's allowed scopes), long-lived access after leaving (cut-off, reconciliation), token forgery (no key in K02, K18 HSM).
- **Uniform errors:** token endpoint returns RFC 6749 errors without reason detail; API returns `k02.forbidden.denied`; reason in K13 (I-21 style). In a further field, `problem`, the token endpoint tells components the code, the evidence entry and where a halt began, so that the chain of errors goes on (ADR-0042); RFC 6749 does not know the field, and clients ignore fields that they do not know. A caller without a certificate does not get it.
- **Personal data:** names and e-mails only in K02, encrypted; tokens and events carry pseudonyms only; logs never contain tokens (only `jti`).
- **Admin access:** admin roles come from IDM groups per area (3.4); K03 decides what they may do with agents and service accounts (group `area-admins`, [part 5](lld-agents.md), 4); no global super-admin; break-glass via K14 with four eyes and K13 entry.
- **Supply chain:** dependencies pinned, SBOM, cosign (ADR-0017).

---

## 10. Tests

| Level | Content |
|---|---|
| Unit | Scope subset, `act` nesting limit, lifetime minimum and caps per step kind, cut-off comparison, pseudonym generation, immutable subject per IDM type |
| Contract | OpenAPI and token schema against the implementation; SCIM compliance suite; OpenID conformance suite for the provider (basic, PKCE) |
| Integration | Entra ID test tenant (RBAC for Applications scope, `Sites.Selected`), Keycloak as bundled IDM and as LDAP broker, Google Workspace; token exchange with DPoP end to end; K18 and K13 in the loop |
| Negative | Each check 1–10 in part 5, 3 individually; exchange without task grant; second token for the same attempt; retry without failure entry; third attempt; agent-to-agent delegation; third `act` level; two audiences; revoked delegator; overdue review; delegation with a stale sign-in; reassigned e-mail with a new subject; user assertion after sign-out |
| Load | 500 exchanges/s per instance, p95 targets |
| Chaos | K13, K18, IDM and database failures per section 8 |

---

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L02-1 | O-03 linkage of person identities across areas | One pseudonym per person, areas as attribute; revisit if a customer needs unlinkable personas |
| L02-2 | Keycloak facts (standard token exchange since 26.2, DPoP since 26.4) | Check against current Keycloak docs before the bundled-IDM package is built. Its SCIM service is checked with 26.8 ([part 4](lld-sign-in.md), 2) and used by the reconciler |
| L02-3 | ~~Four-eyes rule for standing delegations~~ | Decided 14 Dec 2026: no second person; only the delegating person confirms for themselves and their agent |
| L02-4 | SCIM library or own layer | Decided: own layer. K02 keeps few attributes of a person and ignores the rest, so a library for whole resources would bring more than it saves. No compliance suite runs in CI yet |
| L02-5 | User context for targets other than Microsoft 365 | Stage 1: Microsoft 365 only (session-bound OBO, narrowed application permission); Google via domain-wide delegation narrowed per scope in K09, reviewed separately |
| L02-7 | Passkeys cannot sign ML-DSA yet | Dual signature on standing orders (passkey and K18 order key, [part 2](lld-task-plans.md), 7); drop the K18 half when authenticators support ML-DSA |
| L02-10 | Where the token of the person's IDM session is while the session lasts. 5.6 keeps it in memory only. But `k02-token` runs at least twice and without state (7.1), so the question of K09 or K11 can reach another instance than the sign-in did. The token also ends after 60 to 90 minutes, a session after 8 h | Sealed in the database, beside the session, with a data key of its own that K18 wraps and that goes with the session; after its end a silent sign-in at the IDM for a new one. ADR-0020 says "in memory", so this needs a decision |
| L02-6 | Transaction Tokens (IETF draft) for internal propagation | Watch; adopt when it becomes an RFC, mapping `act` and `del` |
| L02-11 to L02-13 | How a step ended, budget for a plan ([part 2](lld-task-plans.md), 11); rights of a service account ([part 3](lld-service-accounts.md), 7) | See there |
| L02-14 | For whom an agent works in the tests of K08 (`environment: test`): there is no person who has delegated, and a test must not act for a real one | A service account of the fixture area whose only user is the component K08; it needs an addition to ADR-0025. Until then a deployment for tests answers `not_built` |
| L02-16 | How long K02 keeps the names of people who have left. Nothing says so, and without a request of the person they stay for ever | Erase them 90 days after `deprovisioned`, like a request of the person but on K02's own account, unless K17 says that a legal hold keeps them. The period is a decision of the controller |
| L02-15 | Nobody is told that a review of an agent becomes due; K02 only stops the agent when it is overdue | A finding two weeks before, which K21 turns into a task of the responsible person |
| L02-17 | Nobody can take the platform from a person at K02 itself. It learns of it from a push or with the next comparison, and a halt covers an agent or an area, not a person (K14 LLD 2). An IDM that does not push leaves up to the interval in between | The IDM stays the only place where a person is disabled. Whoever looks after the connection can ask K02 for a comparison at once. The other way round, somebody stays suspended whom a push has suspended and whose return the IDM never pushed (8), and nobody sees it: the comparison is to count the people who are listed as active but whom a push has suspended, and the health report is to say how many there are |
| L02-18 | How long a comparison itself may take. 6.4 counts it but names no number, so only the interval bounds it | The stand allows one second with some fifty people. A number for large directories needs a measurement with one |
| L02-19 | After a restore of its database K02 does not compare it with the evidence chain. Sessions that people have ended and suspensions count again as they were in the backup, also when the chain has their end; the comparison with the directory (6.4) finds only people who are disabled there. The same will hold for delegations and standing orders | At its start K02 looks for its own entries since the backup, as K05, K09, K18 and K19 do, and ends again what they ended. Until then people do it ([Restore from a backup](../../operations/restore.md), 3) |

---

## 12. Deviations

| Difference to the design | Why | Until |
|---|---|---|
| Only people, their areas, the cut-off list, tokens of components, the sign-in, sessions, and agents with their reviews are built; every other operation answers `501 k02.unavailable.not_built`, and so does `getFacts` about a delegation, a step, a runtime or a requester (3.5) | One piece after the other | The stage of the operation (ADR-0032) |
| An access request brings no delegations, standing orders and order keys, and an erasure ends none (3.7) | There are none yet | They are built |
| `token` refuses tokens of the IDM, `actor_token`, `plan_step` and `retry_of` with the reason `not_built` | They come with Teams, with intermediaries and with agents | They are built |
| The contract already describes service accounts, delegations, deployments, runtimes, grants and plans as parts 2, 3 and 5 say; the operations answer `not_built` until the piece of each exists | The contract comes first (I-21), and K03, K05, K06, K07 and K11 build on it | They are built |
| SCIM answers for people only; the operations for groups do not exist yet | One piece after the other | They are built |
| The reconciler reads SCIM only: not Microsoft Graph, not the Admin SDK of Google, and no manager | K02 cannot prove itself there yet ([part 4](lld-sign-in.md), 5) | Decided, and built with K18 |
| No "strict" mode, no comparison of "standing orders enabled" with the scope in Exchange | Both are about agents | Agents are built |
| Of the findings in 7.2, K21 hears only of a missing mapped group. A changed trust anchor is in the health report only | The others are about agents; for a changed trust anchor there is no evidence type, and no event leaves without its proof | Agents are built; the type exists |
| Nobody gets a user assertion (5.6): `releaseUserAssertion` answers `not_built`, and K09 treats such a source as one that did not answer | It is open where the token of the IDM is (L02-10), and Entra ID cannot be connected yet ([part 4](lld-sign-in.md), 5) | Both are decided |
| Classical algorithms towards the IDM, and what an IDM must offer until Go 1.28 | [Part 4](lld-sign-in.md), section "Deviations" | See there |
