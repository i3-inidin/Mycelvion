# Mycelvion high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.9 (dependency matrix of the trust kernel in 5.2; K18 secrets, ADR-0038; stage 0 and build order in 9, ADR-0032; consistency: K22 in the component count and overview, contradiction handling in F6 as in K05, the K18-D7 exception for keys) |
| **Sources** | [R1] Architecture diagram A4 (14 Dec 2026)<br>[R2] Report "Knowledge acquisition and the learning system" (14 Dec 2026)<br>[E] Decisions [ADR-0001 to ADR-0040](decisions/)<br>[A] Analysis of Custos, Actarius and Mnemosarch (14 Dec 2026; reviews P-01 to P-03; addenda Keyportis P-04 and Sigillarch P-05) |
| **Purpose** | Overall picture of the platform: components, boundaries, data flows, dependencies and rules. Basis for a separate high-level and low-level design per component. |

Marking: whatever comes directly from [R1], [R2] or a decision [E] is marked with its source. **[Assumption]** marks additions that are not in the sources and must be confirmed in the low-level design.

**Changes in 0.5** (trust model, [ADR-0020](decisions/ADR-0020.md) and [ADR-0021](decisions/ADR-0021.md)):
- The customer's IDM is the only identity root; no component requires a credential that it or its dependants issue (I-23). Components prove themselves by certificates from the new component K22.
- Agents hold approvals, never permissions; only the crossings hold credentials (I-22). A right is obtained only for a mandate, through a signed task plan and single-use step tokens.
- Scheduled work runs only from standing orders the person signs; the platform stores no refresh token of a person.
- K09 needs K10 for embeddings (5.2).

**Changes in 0.4** (after an external review of 0.3; consistency only, no new decisions):
- The action path 3.3 names the limit check in K16 between authorisation and rulebook, as decided in O-02.
- The dependency table 5.2 lists K14 for every crossing, K16 for K11, K11 for publishing in K12, and says that K19 verifies K11's signed decision instead of calling K11.
- "If the person goes away, the agent stops" applies to interactive sessions; standing delegations have their own end.
- One sentence on agent-to-agent calls in K06.
- "Installation" and "area" are separate terms (see glossary).
- K05 ranks contradicting sources before it abstains (decision of 15 Dec 2026).

**Changes in 0.3** (after the analysis [A] of the reference projects):
- The action token is created only after authorisation, rulebook and, where needed, approval (3.3).
- The gateway consumes the token before execution and issues an execution receipt that the guardian checks (I-17).
- A third limit on agent rights is added: admission in the registry (I-16).
- Write tokens bind the exact parameters.
- Guardians (K20) and the reporting system (K21) are newly designed.
- K02, K11, K13, K14 and K19 adopt concrete patterns from Custos and Actarius, K09 and K12 from Mnemosarch.
- Microsoft Graph is one of the stage 1 interfaces.
- Code from Custos, Actarius and Mnemosarch may be adopted.
- The former term "tenant" is replaced by two terms: an **installation** is one customer's platform; an **area** is a strictly separated partition within one installation.

**Changes in 0.2:**
- Decisions E-01 to E-13 are incorporated.
- New: K19 token service, K20 guardians and K21 reporting system.
- Agents act only with delegated user rights.
- The model gateway is provider-open, routes, and belongs to stage 1.
- There is one package per customer with three deployment sites.
- Connectors work per open standard.

---

## 1. System context

The platform touches the outside world at three crossings: knowledge, models and actions. People and agents come through the same door ([R1]). From stage 3, outside parties (website visitors, consumers' and partners' agents) reach front agents through a separate external entry of K01; they ask and never act (ADR-0027). In front of the target systems there is an additional last barrier, the guardians ([E] ADR-0005).

```mermaid
flowchart TB
  subgraph Users["Input 1"]
    M[People<br/>Web, Teams, later Slack]
    A[AI agents<br/>MCP, A2A, REST]
    X[Outside parties, stage 3<br/>Website visitors, customers' and partners' agents]
    T[Triggers<br/>Schedules, webhooks, events]
  end
  AV[Oversight and administration<br/>Admins, audit, co-determination, data protection]
  IDM[External IDM<br/>OIDC, SAML, SCIM]

  subgraph P["Platform, one installation per customer"]
    Z[K01 Access] --> IR[K02 Identity, K03 Access decision, K19 Token service]
    IR --> RM[K04 Registry and marketplace]
    RM --> AR[Work: K05 Assistant, K06 Agent runtime,<br/>K07 Workflows, K08 Agent builder]
    AR --> U1[Crossing 1<br/>K09 Knowledge layer]
    AR --> U2[Crossing 2<br/>K10 Model gateway]
    AR --> U3[Crossing 3<br/>K11 Action gateway]
    AR -.-> LS[K12 Learning loop]
    NS[Proof and control<br/>K13–K18, K21, K22]
  end

  M & A & T --> Z
  IDM -- "Users and groups" --> IR
  AV --> NS
  Q[Source systems<br/>open standards] -- "Input 2: content and rights" --> U1
  U2 <--> MO[Models<br/>any provider and local]
  U3 -- "Output 2: actions" --> G[K20 Guardians] --> ZS[Target systems]
  ZS -. "Logs for reconciliation" .-> U3
  Z -- "Output 1: answers, results" --> M & A
  NS -- "Output 3: proofs, export" --> EX[Proofs and export]
  NS -. "Checkpoints" .-> TS[eIDAS time-stamping service]
```

| Boundary | Direction | Content | Source |
|---|---|---|---|
| Input 1 | in | Questions, tasks, agent calls, events | [R1] |
| Input 2 | in | Content and access rights of source systems via open standards, continuously | [R1], [E] ADR-0003 |
| IDM | in | Users and groups via OIDC, SAML, SCIM | [E] ADR-0004 |
| Output 1 | out | Answers with source and status (F6), results | [R1] |
| Output 2 | out | Actions in target systems, through guardians | [R1], [E] ADR-0005 |
| Output 3 | out | Proofs, audit package, complete data export | [R1] |
| Models | both | Model calls to any provider, only through the model gateway | [R1], [E] ADR-0007 |
| Time stamps | out | Hashes of the evidence chain checkpoints | [E] ADR-0006 |
| Oversight | in | Rules, approvals, halts | [R1] |

---

## 2. Building blocks

The identifiers K01 to K22 are the units for which a separate high-level and low-level design is written. The "Stage" column gives the build stage in which the component is first needed.

### 2.1 Access and trust

| ID | Component | Responsibility | Stage | Source |
|---|---|---|---|---|
| K01 | **Access (F1)** | One door for everyone. For people: web app and Teams integration as a chatbot (stage 1), Slack from stage 2. For agents: MCP server, A2A and REST. The same rules apply to both. From stage 3 a separate external entry for front agents (ADR-0027); there, an external customer can prove a customer reference, for example with a passkey bound to it in the platform or in the operator's CRM, which is neither an account nor an IDM (ADR-0031). From stage 4 a phone agent through a connected telephony provider, with speech through K10 (ADR-0029). | 1 | [R1], [E] ADR-0012, ADR-0031 |
| K02 | **Identity (F2)** | *People:* users and groups come from an external IDM via OIDC, SAML and SCIM, independent of the product (e.g. Entra ID, Google Workspace, Keycloak). *Directory:* people, services and agents are identities; areas are strictly separated. *Agent identity* (Custos pattern): three tiers of definition, deployment and runtime. Owner, responsible person, autonomy ceiling and maximum duration are **mandatory fields**. The runtime has its own short-lived key, bound to the access token and the action token. *Access token* (Keyportis pattern, token exchange per RFC 8693): issued by K02; it names the user as `sub`, the agent as `act`, exactly one registered audience, and a scope that can only shrink on exchange. Unknown audiences are rejected, agents get no refresh token, and the session is checked on every exchange. Lifetime for agents by default at most 2 minutes, for intermediaries such as the MCP server at most 5 minutes and never longer than the original token. An access token never replaces an action token; tokens an agent uses are single use per step. A delegation response without reference, timestamp or end is an error, never a permission. *Mandates and task plans* (ADR-0020): a delegation only allows the agent to obtain a right for a mandate (the person's request, a standing order the person signed, a workflow step). For each mandate the agent files a task plan listing every step; K02 checks it with K03, K04, K16 and the K11 rulebook and has it signed. The agent then gets one single-use step token per step and target, with a lifetime from its estimate, capped. One retry per failed step with proof of the failure. K02 maps each person by the IDM's immutable subject, records the sign-in that created a delegation, and stores no refresh token of a person. If the person goes away, an agent in an interactive session stops; a standing delegation (triggers, workflows) ends at its expiry, at its review date without confirmation, on revocation or when the person is deprovisioned. *Delegation* as a separate, persistently stored record with scope (action and resource), reason, expiry, review date and revocation. Only people delegate; agent-to-agent delegation is forbidden, and received rights are not passed on. An agent **always acts in a user's context and only with delegated rights, never with its own**. Its effective rights are the intersection of three limits (I-16). Oversight by the responsible person is checked at every decision. Revocation takes effect from a cut-off time. | 1 | [R1], [E] ADR-0004, ADR-0014, [A] |
| K03 | **Access decision (F2)** | One place decides who may see what and trigger which action, by role, attribute, relationship and purpose. Deny beats allow. Decisions are made here and enforced at the crossings. It governs **authorisation**, not the content of an action (that belongs to the rulebook in K11). Fixed order of checks; every decision carries rule ID and policy version; change and proof in the same transaction (Custos pattern). | 1 | [R1], [E] ADR-0005, [A] |
| K19 | **Token service** | Issues an action token only **after** authorisation (K03), rulebook (K11) and, where needed, human approval have agreed (see 3.3). It takes sender, agent and principal from the verified identity, never from the request. *Fields* per the Custos contract `capability.v1`: principal, agent, runtime key, purpose, action type, tool, target. For write actions, the **exact parameters** are bound via a hash. For read actions, a frame with a budget applies. *Lifecycle* per the Actarius grant: signed, sealed in the evidence chain before issue, valid for seconds to a few minutes (default 5 minutes). Single use is the default for writes; the states are reserved, consumed and invalid. After a restore, all open tokens are revoked. *Keys:* K19 holds **no private key**; it has every token signed by the key service in K18. The same applies to access tokens (K02), the execution receipt (K11) and checkpoints (K13). | 2 | [E] ADR-0004, ADR-0014, [A] |
| K04 | **Registry and marketplace** | One catalogue for people and agents: agents, tools, skills, knowledge spaces, models and apps, each with owner, purpose, risk class and costs. Only registered and approved items run. First an internal catalogue, later a marketplace across customers. Learned procedures are kept here as versioned skills. Stage 1 has a minimal registry for models and agents. | 1 (minimal), 2 | [R1], [R2] |

### 2.2 Work

| ID | Component | Responsibility | Stage | Source |
|---|---|---|---|---|
| K05 | **Assistant (F3)** | Answers questions only from approved evidence, names source and status, and abstains when evidence is missing. When sources contradict each other, it ranks them first (a replacing source beats the replaced one, valid beats expired, authoritative or reviewed beats proven beats proposal); it answers from the higher-ranked source and names the differing one, and abstains only when the contradicting sources rank the same. | 1 | [R1], [R2] |
| K06 | **Agent runtime** | Every session runs isolated, delegated or autonomous. At most two of three at once: untrusted input, sensitive data, external effect. Autonomous sessions and those started by triggers also run on behalf of their user, with a delegation granted in advance and limited in time. An agent calls another agent only as a tool, in its own session and under its own delegation from the same person (stage 3); rights are never passed on. | 2 | [R1], [E] ADR-0004 |
| K07 | **Workflows and standard apps** | Triggers, steps and approvals by people. Standard apps are connected, not rebuilt. | 2 | [R1] |
| K08 | **Agent builder** | Templates, tests and quality measurement. Publishing goes into the registry, never directly into operation. | 2 | [R1] |

Between work and the crossings: **every call carries identity, principal and purpose** ([R1]).

### 2.3 Crossings

| ID | Component | Responsibility | Stage | Source |
|---|---|---|---|---|
| K09 | **Knowledge layer (crossing 1)** | *W1 connectors* per open standard instead of per product: MCP, REST with OpenAPI, OData, Microsoft Graph, WebDAV, IMAP, Git and S3 in stage 1; special routes such as browser automation for legacy systems from stage 2. Access rights are taken over either by live retrieval on the user's behalf (OAuth On-Behalf-Of, the source checks itself) or by indexing only with rights information. *W2 source store:* the original is authoritative. *W3 derivatives:* full-text and vector index, statements, glossary and graph, versioned and reproducible, in separate specialised systems per purpose. *F4 retrieval:* rights and purpose are checked per hit immediately before release; anything denied stays invisible. *Statements with status:* source, owners, validity, second review; relations supports, contradicts, replaces. *Memory* as a derivative with source reference. Deletion propagates to all derivatives; derivatives from several sources become invalid as soon as one of them is deleted, and after a restore, deletions are reapplied. *Mnemosarch patterns:* fixed query snapshot per query (data, rights, deletions), evidenced text passages, provenance of every derivative, no hint of hidden hits, not even through counts. Mnemosarch is a candidate for originals and full text; the LLD compares it with standard systems, without a hard dependency in stage 1. | 1 | [R1], [E] ADR-0001, ADR-0003, ADR-0015, [A] |
| K10 | **Model gateway (crossing 2, F5)** | One route to all models, **provider-open**: any number of commercial providers and locally operated models. *Model registry* with capabilities (e.g. text, reasoning, code, image, research), prices, data location and quality scores from our own tests. *Routing* by task, complexity, cost and availability, fixed or automatic (best suitable or cheapest reachable model), with a fallback route on failure. *Rules and budgets* per area, group and user. *Data class before routing:* the policy checks for each call whether this data class may go to this provider. *Masking* of personal data. No call bypasses the gateway. | 1 | [R1], [E] ADR-0007, ADR-0013 |
| K11 | **Action gateway (crossing 3)** | *H1 declare:* the agent declares a typed action with parameters and purpose. *H2 decide:* first authorisation via K03 (user right, delegation, agent admission), then behaviour according to the rulebook (Actarius pattern). The rulebook consists of signed, versioned rule documents with owner, reason code and three tiers (baseline rule, default, exception); an exception never overrides a baseline rule. Result: allow, deny or refer. *Referral:* a person who is not the principal confirms with a justification. The agent then declares **again** and gets a new decision. *H3 release:* only on "allow" does K19 issue the action token. *H4 execute:* the gateway checks the signature, computes the parameter hash itself and checks the content. It then checks halt and clock, **consumes the token before execution**, checks the halt again and executes. The token is consumed only after all other checks have passed, so a faulty request does not invalidate a valid token (Sigillarch pattern). After a crash, an action is at worst "unresolved", never duplicated. Halting is not the same as denying: if a dependency fails, the gateway halts. For the target, the gateway issues a signed **execution receipt**, bound to token, target and content hash. *User context:* for mailboxes, files and similar targets, the gateway acts with a user token (e.g. OAuth On-Behalf-Of via Entra ID), otherwise with its own credentials. Agents never receive credentials. This route must be newly designed in the LLD. *H5 verify:* an observer reconciles the targets' logs with the tokens. Tool classes are grouped by what the target can prove. Tools sit behind as MCP servers or APIs. The gateway limits which personal memory entries reach which tool call. Rejected content and findings go to K21. | 2 | [R1], [R2], [E] ADR-0005, ADR-0014, [A] |
| K20 | **Guardians** | Last barrier in front of the target systems; newly designed because the Actarius model runs in the gateway's process and checks no tokens. *Independent:* own process, own configuration and own keys; operated separately from the gateway. *Checks:* the action token's signature, the gateway's execution receipt (do target and content hash match?) and the content against the rulebook's prohibitions. *May only restrict, never allow.* *Form:* as a service in front of a target or as an extension of a (reverse) proxy. Because a proxy sees only HTTP and not a typed action, each protocol needs a translator (e.g. Microsoft Graph, SMTP, a target system's REST API). *Detection profile:* what is detected and what is explicitly not (e.g. paraphrases, images) is published. *Probe:* regular test actions (e.g. every 15 minutes) check that the guardian still blocks; a failed probe is an incident for K21. *Limits* such as sends per agent and recipient per period. | 2 | [E] ADR-0005, ADR-0014, [A] |

### 2.4 Learning

| ID | Component | Responsibility | Stage | Source |
|---|---|---|---|---|
| K12 | **Learning loop** | Fourth path next to F, W and H, with six steps from L1 record to L6 measure and recall (see 3.4). The experience store is a **separate service** with its own pseudonymised storage, separate from the evidence chain and the knowledge layer. The "proven" status and automatic promotion are managed here, not in the knowledge layer. Whatever an agent stores is always marked "generated" and needs a source; a model proposal never becomes "reviewed" by itself; a person creates a new statement instead. Results go into the knowledge layer (K09) as statements with status and into the registry (K04) as versioned skills. | 1 (L1, personal memory), 2–4 | [R2], [E] ADR-0008, [A] |

### 2.5 Proof and control

Every layer writes here. Nothing takes effect outside without an entry ([R1]).

| ID | Component | Responsibility | Stage | Source |
|---|---|---|---|---|
| K13 | **Evidence chain** | Every decision, every retrieval, every action, chained without gaps and independently verifiable: sequence number and hash chain, **Merkle checkpoints**, witnessed by a **qualified time-stamping service under eIDAS**. Personal parts are erased through keys, so the entry stays verifiable. What is recorded is *which* memory entry was used, not its content. | 1 | [R1], [R2], [E] ADR-0006, [A] |
| K14 | **Kill switch** | Stops an agent, tool, action type, task, single token or the whole installation. Runs independently of decision and proof. Halting the whole installation needs two people or a documented review. Lifting a halt starts with an observation phase. If the crossings' query goes unanswered, they halt. | 1 | [R1], [A] |
| K21 | **Reporting system** | New development; the reference project has only individual parts. *Inputs:* observer findings (H5: action in the target without a matching token, or the reverse), rejected content from K11 and K20, failed guardian probes, obligations past their deadline, anomalies from K15 (e.g. an unusual accumulation of rejections for one agent). *Processing:* grouping into incidents, severity, responsibility (owner and responsible person of the agent, owner of the tool). *Outputs:* revalidation of the agent in the agent builder (K08, tests against the reported cases) with a block until completion; triggering the kill switch (K14) by rule; notifying the responsible person. *Limit:* reports concern agents and tools, never people's performance (I-12). | 2 | [E] ADR-0005, ADR-0014, [A] |
| K15 | **Observability and quality** | Tracing per request, measurement of answer quality (targets in 7.1). Usage is evaluated only in aggregate. | 1 | [R1], [E] ADR-0009 |
| K16 | **Costs** | Attribution per agent, group, user and area. Budgets with a hard stop, tiered per group (e.g. apprentices, business units, research); basis for routing in K10. | 1 | [R1], [E] ADR-0007 |
| K17 | **Co-determination and data protection** | Review role for employee representatives, AI fact sheet, pilot mode, access and erasure with proof. | 1 | [R1] |
| K18 | **Keys, package and operations** | One installable package per customer (containers, Kubernetes with Helm; k3s for installations on one or a few VMs) for three deployment sites (see 7.2). Keys per installation, held by the customer on request. *Key service* as a replaceable interface: sign, wrap keys, destroy with signed proof; private keys never leave it, except ML-DSA keys in a store without ML-DSA, which the facade unwraps into locked memory for at most 5 minutes (K18-D7). Candidates are Sigillarch, Azure Key Vault, an HSM and OpenBao. For tokens leaving the platform, a classic signature algorithm (e.g. ES256), because external services often do not yet accept post-quantum signatures. A separate key per user for personal storage, grouped in key rings that can be destroyed together. K18 recognises callers by their K22 certificate and needs a person's access token only for person-bound keys (ADR-0020). *Secrets:* the credentials that the crossings and `k01-front` hold for outside systems, readable only by their owner's certificate (ADR-0038). Automatic, frequent updates with rollback. | 1 | [R1], [R2], [E] ADR-0002, ADR-0017, [A] |
| K22 | **Certificate authority** | Issues the ML-DSA-65 certificates with which components prove which component they are (mTLS, SPIFFE-style IDs, 24 hours) from an installation root, and distributes trust bundles. CA keys stay in a key store. Independent of K18 and K02, so that no component checks credentials it issued itself (I-23). Built from Catenarch; can run on its own but is part of the platform. | 1 | [E] ADR-0020, ADR-0021 |

---

## 3. Paths through the platform

### 3.1 F: Question ([R1])

1. **F1 Access:** A person (web, Teams) or an agent (MCP) asks a question.
2. **F2 Sign-in and access:** The identity is verified. An agent carries its user's delegation.
3. **F3 Assistant:** accepts the question.
4. **F4 Retrieval:** The knowledge layer returns only evidence for which rights and purpose have been checked per hit. With live retrieval, the source additionally checks on the user's behalf.
5. **F5 Model:** The model gateway selects a model by data class, rule, budget and task, and the model writes the answer.
6. **F6 Answer:** The answer names source and status. If evidence is missing, the assistant abstains. If sources contradict, the higher-ranked side is used and the other is shown as differing; if both sides rank the same, the assistant abstains (K05 LLD 2.3).

Every step writes an entry to the evidence chain.

### 3.2 W: Knowledge ([R1])

W1 to W3 run continuously in the background:
- **W1:** Connectors per standard take over content and access rights.
- **W2:** The source store keeps the original.
- **W3:** Derivatives are generated with versions.

Deletions propagate.

### 3.3 H: Action ([R1], [E] ADR-0004, ADR-0005, ADR-0014)

0. **Mandate and task plan (K02, ADR-0020):** The agent acts only for a mandate and only within a signed task plan that lists this action as a step. Without it, no step token and no action token are issued.
1. **H1 declare:** The agent declares a typed action with parameters, target and purpose, on behalf of its user, naming the plan step. It identifies itself with its runtime key and its step token.
2. **Authorisation (K03):** Does the user have the right? Is there an active delegation from exactly this user to this agent that covers action and resource? Is the agent admitted for it in the registry? Is the responsible person active? Deny beats allow. If anything is missing, the action is denied.
3. **Limits (K16):** The quantities of the action type (e.g. amount, number of sends) are checked against daily limits and budgets and reserved until execution or withdrawal (O-02). If a limit is exceeded, the action is denied.
4. **H2 rulebook (K11):** Code of conduct and prohibitions. Result: allow, deny or refer, each with rule ID and catalogue version.
5. **Referral:** A person who is not the principal confirms with a justification. The agent then declares again and goes through steps 2 to 4 once more; if anything changed, the approval does not apply.
6. **H3 token (K19):** Only on "allow" is the action token issued for the plan step and sealed in the evidence chain. For writes it is bound to the exact parameters and usable only once. If the step fails, one replacement token may be issued against proof of the failure; an unresolved write is first resolved by H5.
7. **H4 execute (K11):** The gateway checks signature, parameter hash and content, then halt and clock. It consumes the token and checks the halt again. It then executes in the user context or with its own credentials and issues the execution receipt.
8. **Guardian (K20):** Immediately in front of the target system, it checks token signature, execution receipt and prohibitions. It can only block.
9. **H5 verify:** An observer reconciles the target system's logs with tokens and receipts.

H5 also delivers the outcome signal for the learning loop ([R2]). Denials, blocks and deviations go to the reporting system (K21).

```mermaid
sequenceDiagram
  participant Ag as Agent
  participant G as K11 Action gateway
  participant Z as K03 Access decision
  participant L as K16 Costs
  participant T as K19 Token service
  participant Gu as K20 Guardian
  participant Tgt as Target system
  Ag->>G: H1 declaration (type, parameters, target, purpose)
  G->>Z: User right, delegation, admission?
  Z-->>G: yes / no
  G->>L: Limits and budget (reserve)
  L-->>G: yes / no
  G->>G: H2 rulebook: allow / deny / refer
  G->>T: Request token (only on allow)
  T-->>G: Action token (signed, sealed)
  G->>G: H4 check, consume token, issue receipt
  G->>Gu: Call with token and execution receipt
  Gu->>Gu: Check signature, receipt, prohibitions
  Gu->>Tgt: Execute (or block)
  Tgt-->>G: Acknowledgement, later logs for H5
```

### 3.4 L: Learning ([R2])

| Step | Content | Components involved |
|---|---|---|
| L1 Record | Per run: task, evidence used, tools, access route (API, MCP), error codes, steps, iterations, draft versions, corrections, outcome, feedback. Each part carries its origin: agent action, tool response, user feedback or content read. The platform records at the crossings. | K09–K11, K12, K15 |
| L2 Evaluate | A separate run after completion. Only external signals count: tool response, extent of corrections, user decision, reconciliation in the target system (H5). | K12, K11 |
| L3 Condense | Assignment to a level; confirmation of or contradiction to existing entries; otherwise a proposal with a reference to the run. | K12 |
| L4 Review | Promotion only under the conditions in 4.3; depending on risk, approval by an owner. | K12, K03 |
| L5 Publish | Facts as statements with status in K09, procedures as versioned skills in K04, each with scope, owner and expiry date. A write to shared knowledge is an action. | K09, K04, K03 |
| L6 Measure and recall | Effect per entry; what does not help expires; what is wrong is withdrawn everywhere. Recurring failures go to the tool's owner. | K12, K15 |

---

## 4. Knowledge and memory model

### 4.1 Four statuses per entry ([R2])

| Status | Meaning |
|---|---|
| Authoritative | Original from a source system |
| Reviewed | Confirmed by an owner |
| Proven | Learned by the system and confirmed by repeated, independent success |
| Proposal | Derived by the system from runs, not yet confirmed |

The assistant shows the status with every answer. A proposal never silently becomes "reviewed".

### 4.2 Three levels ([R2])

| Level | Example | Who reads it | When it applies |
|---|---|---|---|
| Organisation: tools and procedures | "Customer data comes via the MCP access; the API broke off on this query" | All agents allowed to use the tool | As a proposal immediately, as proven after independent successes |
| Team: knowledge about the customer | "Customer G expects the order number in the subject line" | Whoever may see the customer | After confirmation by the account owner |
| User, per customer | "Mails to customer G formal, delivery date in the first sentence" | Only the user and agents acting for them | From the next mail |
| User, general | "Customer mails short and with bullet points" | As above | After the same pattern with several customers or after a follow-up question |

Assignment rules:
- If the same user makes the same correction for several customers, it is their style.
- If several users make the same correction for the same customer, it is down to the customer. This is detected only from released entries; private stores are never compared.
- Content moves up only with the user's consent.
- Process patterns without content move up automatically.

In case of contradictions: binding requirements beat personal preferences, these beat recommendations, and the more specific beats the more general.

### 4.3 Promotion from proposal ([R2], [E] ADR-0010)

- Only runs with an external signal count, from different principals and on different days.
- The success rate is decisive, where possible compared with runs without the entry.
- Every entry is bound to the tool version and expires without renewed confirmation.
- A failure demotes. Failure entries carry cause and error code and are retried after they expire.
- Shared entries that control writes or external effects need the status "reviewed".
- Counters for "helpful" and "harmful" per entry; entries are extended step by step.
- **Starting values (configurable per installation):**
  - "proven" after 5 successes from 3 principals on 3 days for entries that only shape answers; entries that steer writes or external effects need more successes, principals and days, a review (four eyes for external effects) and expire sooner (ADR-0039)
  - back to "proposal" after 2 failures or a new tool version
  - expiry after 90 days without confirmation

At the personal level, an explicit instruction from the user applies immediately. The user can view, change and delete every entry.

### 4.4 Core data objects [Assumption]

| Object | Content (outline) | Owner |
|---|---|---|
| Identity | Person (from IDM), service or agent; area; agent in three tiers (definition, deployment, runtime) with mandatory fields owner, responsible person, autonomy ceiling, maximum duration | K02 |
| Delegation | Delegator, agent, scope (action and resource), reason, expiry, task, review date, revocation with cut-off time; for autonomous agents limited in time and granted in advance | K02 |
| Access token | User (`sub`), actor (`act`), audience (exactly one service), scope, reference to the delegation, binding to the runtime key, validity (agent ≤ 2 min, intermediary ≤ 5 min); for agents single use per plan step (claim `stp`), otherwise reusable until expiry; never on its own authorises an action | K02 |
| Mandate | Reason to act now: the person's request, a standing order fire, a workflow step | K02, K06, K07 |
| Task plan | Principal, agent, delegation, mandate, purpose, deadline, steps (crossing, action type or tool, target, scope, data class, estimated duration); signed; closed with the task | K02 |
| Standing order | Person, agent, task, scope (own resources only), schedule, expiry; dual-signed by the person (passkey and K18 key) | K02, K06 |
| Action token | Principal, agent, runtime key, purpose, action type, tool, target, parameter hash (write) or frame with budget (read), validity, state (reserved, consumed, invalid), signature | K19 |
| Execution receipt | Token ID, target, content hash, timestamp, gateway signature | K11, K20 |
| Access rule | Rules by role, attribute, relationship, purpose | K03 |
| Behaviour rule | Rule document: tier (baseline, default, exception), reason code, owner, source, affected action types, data class; signed and versioned | K11, K20 |
| Report and incident | Source (gateway, guardian, observer, probe, obligation, observability), agent, tool, rule, severity, responsibility, revalidation status | K21 |
| Registry entry | Type (agent, tool, skill, knowledge space, model, app), owner, purpose, risk class, costs, version, approval state | K04 |
| Model entry and routing rule | Provider, model, capabilities, price, data location, quality scores; rules by task, group, user, data class | K10 |
| Budget | Area, group, user, agent; limit and consumption | K16 |
| Source and original | Content, the source's access rights, provenance, connector standard | K09 (W1, W2) |
| Derivative | Index entry, statement, glossary or graph node, with version and reference to the original | K09 (W3) |
| Statement | Text, status, source, owners, validity, second review, relations, scope | K09 |
| Memory entry | Level, status, scope, tool version, counters, expiry date, references to runs | K09, K12 |
| Run (episode) | Record per L1, pseudonymised, with origin per part | K12 |
| Action | Declaration (type, parameters, purpose, target), decision with rule and catalogue version, approval, token, execution receipt, outcome (incl. "unresolved"), reconciliation | K11 |
| Evidence entry and checkpoint | Chained entry; signed checkpoint with eIDAS time stamp | K13 |

---

## 5. Dependencies

### 5.1 What does not run without what ([R1], [E])

- No verified identity, no access, for people as for agents.
- No delegation from a user, no agent action.
- No registry entry, no agent, tool or model runs.
- No rights check, no evidence; no evidence, no answer.
- No action token and compliant content, no action; only the gateway holds credentials.
- No proof, no crossing: if the chain fails, the platform halts.

### 5.2 Component dependencies [Assumption, derived]

**Trust kernel (stage 0, ADR-0032, E0-4).** What each component needs to start, during a call, and only afterwards. "Halts" means that the call is refused with a `halted` code and nothing takes effect (I-03). The failure chapters of the LLDs have every case and number; `stand check outages` takes the parts away one by one and compares ([tools/stand](../tools/stand/README.md)).

| Component | To start | During a call | Only afterwards | When it is missing |
|---|---|---|---|---|
| K22 Certificate authority | Installation root, key store | Key store | K13 | Key store: no certificate is issued. K13: entries wait, K22 goes on |
| K18 Keys (`k18-keys`) | K22, its database, key store | K14 (state), K02 (keys of a person), K17 (legal hold before a destruction) | K13 (takes the journal, knows what is destroyed) | Database or key store: halts. K14: as during a halt. K13: after 15 minutes only the keys for checkpoints work; after a start, keys that can end (tokens, task plans, rings) wait until it has said which are destroyed, unless its database was in use within the last five minutes (K18 LLD 6.2). K02, K17: only what needs them halts |
| K18 Features and secrets | K22, `k18-keys`, K13, K14, their database | K13 and K03 for a change, K13 for reading a secret, `k18-keys` for sealed values | Event transport | K13: no change, no secret. K03: no change. Feature state unknown for 60 seconds: switched off |
| K13 Evidence chain | K22, K18 (signature of the last checkpoint), its log and database | K18 for personal parts; K02 and K03 for a person who reads | K18 (new checkpoints), time-stamping service, event transport | Log or database: halts, and K14 stops the installation. K18: only entries with personal parts halt, after a start all. Time stamps: added later, the gap is recorded |
| K14 Kill switch | K22, its volume, a majority of its nodes | K02 and K03 for the order of a person, K18 to release | K13, K19, K15, event transport | Majority: no orders, crossings halt after 30 seconds. K13 or K18: K14 itself halts the installation. K02 or K03: remembered roles can halt for a while, never release |
| K02 Identity | K22, its database | K18 and K13 for every token and sign-in, external IDM for a sign-in, K03 for administrators, K04 for agents | IDM (comparison), K17, event transport | Database, K18 or K13: halts. IDM: no new sign-in, sessions go on. K03, K04: only what needs them halts |
| K03 Access decision | K22, K02, K13, K14, its database; K18 if an area has rules of its own | K13; K02 (facts, 10 seconds old at most), K04 (admissions, 60 seconds), K14 (state, 30 seconds) | K18 (signatures, features), database (rules in memory for 4.5 minutes) | K13, or facts, admissions or state older than that: halts. K18: decisions go on, no new rules |

- **Nobody waits in a circle (I-23).** K22, K18, K13 and K14 are ready without K02, and K02 without K03, K04 and K17. "To start" says when a unit is ready; the processes can start in any order and wait (K18 LLD 5.6).
- **K22 is missing:** everybody goes on for at least 8 hours with the certificate they have. A unit that starts gets none and waits. After 1 hour without a revocation list a unit takes no certificate that it has not checked before (K22 LLD 5).
- **Telemetry to K15** never holds up a call.

**All components.** The later stages extend the matrix for their components before they are built; until then this table says what they need.

| Component | needs |
|---|---|
| K01 Access | K02, K03, K13, K14; for agent functions K04 (directory), K06 (sessions), K11 (referrals); K05, K09, K16, K17 for the self-service views; K07 for hand-overs from front agents; K10 for speech (phone agent, stage 4) |
| K19 Token service | K02 (access token), K03, K14, K16, K18 (signing), K13; verifies the decision K11 signs, without calling K11 |
| K04 Registry | K02, K03, K13 |
| K05 Assistant | K01, K03, K09, K10, K13, K14 |
| K06 Agent runtime | K02, K03, K04, K05, K09, K10, K11, K13, K14, K16, K19 |
| K07 Workflows | K04, K06, K11, K13 |
| K08 Agent builder | K04, K15 |
| K09 Knowledge layer | K02, K03, K10 (embeddings), K13, K14, K18 |
| K10 Model gateway | K02 (groups, for routing rules), K03, K04, K13, K14, K16, K18 (credentials of the providers) |
| K11 Action gateway | K03, K04, K13, K14, K16, K18, K19, K21 |
| K20 Guardians | Verification keys of K19 and K11, prohibitions from the rulebook, K13, K14, K21 |
| K12 Learning loop | Stage 1 (L1, personal memory): K02 (whether somebody has left), K05, K09, K13, K18. Later: K04, K03, K11 (H5 signal; L5 publishing as actions), K15, K17 |
| K21 Reporting system | K08 (revalidation), K11, K13, K14, K15, K20 |
| K15 Observability | K13 |
| K16 Costs | K02 (groups), K03 (administration, reports), K13; K17 for data requests |
| K17 Co-determination, data protection | K09, K12, K13 |

Every component that serves or calls over mTLS also needs K22.

---

## 6. Cross-cutting rules (invariants)

These rules apply to every component and are checked in every low-level design.

| No. | Rule | Source |
|---|---|---|
| I-01 | Every call carries identity, principal and purpose. | [R1] |
| I-02 | Read only through crossing 1, write only through crossing 3, models only through crossing 2. | [R1] |
| I-03 | Nothing takes effect outside without an evidence entry; if the chain fails, the crossings halt. | [R1] |
| I-04 | Rights and purpose are checked per hit immediately before release. | [R1] |
| I-05 | Deny beats allow. | [R1] |
| I-06 | Only people delegate. Whoever gave a task does not approve it themselves. A service account's rights are requested by its accountable owner and approved by two area administrators; it never delegates or approves (ADR-0025). | [R1], ADR-0025 |
| I-07 | An agent session has at most two of three: untrusted input, sensitive data, external effect. Returning a result to the principal through K01 is not an external effect; structured availability (free/busy, rooms) is not untrusted input. | [R1] |
| I-08 | The original is authoritative; everything else is a versioned, reproducible derivative. | [R1] |
| I-09 | Deletion propagates to all derivatives, including learned entries. | [R1], [R2] |
| I-10 | Learning happens only from actions, tool responses and user feedback, never from content read. | [R2] |
| I-11 | Shared knowledge never comes from a single run. | [R2] |
| I-12 | No learning about people. Per-person metrics stay in the personal store and move up only aggregated per task type. | [R2] |
| I-13 | The personal store is technically readable only by the user and agents acting for them, not even by administrators. | [R2] |
| I-14 | Model weights are not changed from use. | [R2] |
| I-15 | Areas are strictly separated; each installation has exactly one customer. Only the address book, free/busy times and inbound agent requests may cross areas of one installation; content never does (ADR-0024). | [R1], [E] ADR-0002, ADR-0024 |
| I-16 | An agent never acts with its own rights. Its effective rights are the intersection of three limits: its user's rights, the delegated scope and the agent's admission in the registry (K04). Admission only restricts and never grants rights. | [E] ADR-0004, ADR-0014 |
| I-17 | Every action needs a valid action token. The gateway consumes it before execution and issues an execution receipt; the guardian independently checks token signature and receipt. A token is created only after authorisation, rulebook and, where needed, approval. | [E] ADR-0004, ADR-0005, ADR-0014 |
| I-18 | Authorisation (may the action happen?) and behaviour (may this content go out?) are checked separately and in sequence. | [E] ADR-0005 |
| I-19 | The data class decides before routing which models a call may reach. | [E] ADR-0007 |
| I-20 | No mandatory dependency on services of a particular cloud provider; every component runs as a container at all three deployment sites. | [E] ADR-0002 |
| I-21 | Every connection between components is described as a language-neutral contract before code (e.g. OpenAPI, Protobuf, AsyncAPI). | [E] ADR-0001 |
| I-22 | An agent holds approvals, never permissions. Only the crossings hold credentials for sources, models and targets, and use them only for a step of a signed task plan. An organisational agent acts under a service account's rights, never with its credentials (ADR-0025). | [E] ADR-0020, ADR-0025 |
| I-23 | No component requires a credential that it, or a component depending on it, has to issue. | [E] ADR-0020 |

---

## 7. Cross-cutting concerns

### 7.1 Pilot targets ([E] ADR-0009)

| Metric | Target |
|---|---|
| Answers with evidence and status | 100 % (rule) |
| Correct abstention when evidence is missing or contradictory | ≥ 90 % |
| Correct, evidenced answers on the test set | ≥ 80 % at launch, ≥ 90 % after three months |
| Rights violations in retrieval | 0 |
| Gaps in the evidence chain | 0 |
| Assistant response time, 95th percentile (ADR-0040) | Simple questions: first verified claim ≤ 3 s, complete ≤ 6 s. Complex questions (summaries, several queries, live rights checks): first claim ≤ 5 s, complete ≤ 15 s. Agent runs: no end-to-end target |
| Usage | only per task type, never per person |

Measured on a demo data set with a test set.

### 7.2 Operations ([E] ADR-0002)

| Deployment site | Operated by | Suits |
|---|---|---|
| A. In the customer's Azure tenant (Managed Application or Helm on AKS or VMs) | Us with limited access, or the customer | Customers with Microsoft 365 and Azure |
| B. In the customer's data centre or another cloud | The customer or a partner | Regulated customers, public authorities |
| C. Operated by us in a European cloud, one installation per customer | Us | Customers without their own operations; pilot and demo |

### 7.3 Further settings

| Topic | Setting | Source |
|---|---|---|
| Law | The owner is INIDIN OÜ (Estonia). The legal frame is Estonian and EU law (GDPR, AI Act, NIS2, Cyber Resilience Act, Data Act). Customers' national law, e.g. on co-determination, is supported by the platform through K17. | Project brief |
| Legally restricted features | Mycelvion builds the full feature list. Features whose use depends on country, jurisdiction or time are switchable features in a signed catalogue; the operator switches them per area, off is one step, on is a deliberate step, every switch is evidenced. Hard limits (AI Act Art. 5, GDPR Art. 22, the AI notice, the product boundary against assessing people, the invariants) have no switch. No legal sign-off by us is a go-live gate. | [E] ADR-0028 |
| Licence | AGPL-3.0, permanently, without a dual licence and without a CLA. Source code of our own instances is also provided to customers. Dependencies only from an allow list (MIT, BSD, Apache-2.0, MPL-2.0, LGPL, GPL-3.0, AGPL-3.0), checked automatically. Contributions with DCO (proposed). Code from Custos, Actarius, Mnemosarch, Keyportis and Sigillarch (also AGPL-3.0, same owner) may be adopted; adopted parts name origin and commit. Whether a product is integrated or its pattern ported is an architecture decision per component. | [E] ADR-0011, ADR-0016 |
| Languages | For each component the language that best fits the use case; choice and rationale in the component's LLD. | [E] ADR-0001 |
| Data storage | Separate specialised systems per purpose from day one (incl. originals, full text, vectors, graph, metadata, evidence chain, experience store). The LLDs of K09, K12 and K13 choose the concrete systems. Our own Mnemosarch is evaluated for special cases. | [E] ADR-0001 |
| Security | Isolated sessions, short-lived action tokens, rulebook in the gateway, guardians, kill switch, reporting system, memory protection | [R1], [R2], [E] |
| Data protection | Masking at the model gateway, data class before routing, pseudonymised experience store, access and erasure with proof | [R1], [R2], [E] |
| Protocols | MCP, A2A, REST at the access layer; Teams bot; MCP or API for tools; OIDC, SAML, SCIM for the IDM; MCP, OpenAPI, OData, Microsoft Graph, WebDAV, IMAP, Git, S3 for sources | [R1], [E] ADR-0015 |

---

## 8. Decisions, reviews and open questions

The decisions are recorded as [ADRs](decisions/) (ADR-0001 to ADR-0040).

**Completed reviews** (analysis [A] of 14 Dec 2026, Keyportis and Sigillarch as addenda):

| No. | Review | Result |
|---|---|---|
| P-01 | Custos | Patterns for K02 (three-tier agent, delegation, oversight) and fields for K19 (`capability.v1`, there only as a contract) |
| P-02 | Actarius | Patterns for K11, K13, K14 and the K19 lifecycle (grant). K20 and K21 need a new design. |
| P-03 | Mnemosarch | Patterns for K09 and K12; candidate for originals and full text, not for graph or vectors; single node only |
| P-04 | Keyportis | Does not replace K19 but covers the step before it (access token). Patterns for K02 (token exchange, audiences, strict delegation check), for K01 and K09 (intermediary pattern at the MCP server), for K18 and K19 (separate signing process) and for K13 (no log, no output). Not integrated: no connection to external IDMs, delegation without a real source. The K02 LLD compares Keyportis with Keycloak. |
| P-05 | Sigillarch | Key management (KMS), not an issuer of action tokens. Candidate for the key service in K18 and signer for K02, K11, K13 and K19; model for O-04 and for consuming the nonce last. Limit: built only for dedicated VMs, no Kubernetes package, no HSM. |

**Resolved points** (14 Dec 2026, [ADR-0017](decisions/ADR-0017.md); O-03 on 15 Dec 2026, [ADR-0020](decisions/ADR-0020.md)):

| No. | Question | Result |
|---|---|---|
| O-01 | Evaluate the rulebook with an existing rule language? | Yes. Rule documents remain the format, OPA/Rego is the evaluator (K11, K20). |
| O-02 | Where do authorisation-like parts of the Actarius rulebook go? | Roles such as `payment.approve` → K03; daily limits and read budgets → K16; content rules stay in K11. Check order K03 → K16 → K11 → token (K19). |
| O-05 | Licence files in Custos, Actarius and Mnemosarch | All four repos (with Keyportis) have a `LICENSE` with AGPL-3.0 (checked in [A]). Still to fix: `Cargo.toml` in Mnemosarch (says Apache-2.0) and `package.json` in Keyportis (says UNLICENSED). |
| O-03 | Execution in the user context | Interactive runs: On-Behalf-Of with the person's live session token, held by the crossing for the session only. Scheduled runs: person-signed standing orders, executed with an application permission the customer narrows (Exchange RBAC for Applications, `Sites.Selected`), own resources only. No refresh token is stored; the agent never sees a user token. |

**Open points before the low-level designs:**

| No. | Question | Affects |
|---|---|---|
| O-04 | Provable erasure through key destruction: **model available** (Sigillarch destroys with a signed certificate and names the date from which no backup contains the key). To be checked in the K18 LLD: whether Key Vault or an HSM at the customer provide equivalent proof; adapt the connection in Mnemosarch (`mn-sigillarch`). | K13, K18, I-09 |

---

## 9. Next steps: document structure per component

Each component K01 to K22 gets two documents:

```
docs/
  00-project-brief.md
  01-high-level-design.md
  02-interface-catalog.md            all connections as contracts (I-21)
  decisions/                         ADRs
  components/
    K01-access/
      hld.md   Purpose, responsibility, boundaries, interfaces, dependencies, invariants
      lld.md   Data model, APIs with schemas, flows, failure cases, security, tests, operations
    …
contracts/                           machine-readable contracts (OpenAPI, AsyncAPI, Protobuf, JSON Schema)
```

Order in which the designs were written, by build stage 1 and dependencies. It is not the build order: building follows the stages of the project brief, starting with stage 0, the trust kernel (ADR-0032).

0. K22 Certificate authority (ADR-0021)
1. K18 Keys, package and operations
2. K13 Evidence chain
3. K02 Identity
4. K03 Access decision
5. K09 Knowledge layer (with a comparison of Mnemosarch against standard systems)
6. K10 Model gateway and K16 Costs
7. K05 Assistant
8. K01 Access (web, Teams, MCP, REST)
9. K12 Learning loop (L1 and personal memory)
10. K14 Kill switch, K15 Observability, K17 Co-determination and data protection
11. Stage 2: K19 and K11 together, K20, K21, K04, K06, K07, K08
