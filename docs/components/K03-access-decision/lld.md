# K03 Access decision: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.33 (after a loss policy administrators look at the versions after the release, 5.4; draft 0.32: what counts after K13 has begun a new epoch, and what nobody can see then 5.4, 11, 12; an instance starts although an area has a wrong signature 5.1, 5.3, 5.4, 9, 12; who administers policy sets and who stops is the same in every area 5.1; how an area that halts comes back 5.4, 9 to 12; quality runs 4, 4.1, 5.1; administration of agents and service accounts 4, 4.1, 5.1; review role and pilot mode 4, 5.1; tasks of a workflow for a group 4, 5.1; the store and the evidence chain 5.4, 8 to 11; rules of a service account 5.2; agents: request 2, steps 3.1, scopes 3.2, autonomy 3.3, reasons 3.4, what K02 and K04 say about them 3.5, steps of a plan 3.6, listed agents and the space of a document 4.1; operator features in the rules of an area 5.1, 5.2, 8, 9; when an activation is answered 5.3; IDs and areas of rule sets and scopes 4.1; decisions that were made before 10.1; data requests, legal holds and incidents 4, 4.1, 5.1; approval of referred actions and administration of the rules of K11 4, 5.1; admission of models 3.1, 3.4, 8; shadow mode 5.2; administration of models 4.1, 5.1, of sources, knowledge spaces and costs 4, 4.1; reading registry entries, the responsible person of an entry 4; how the instances agree on the rules in force 5.3, 8, 9; names, limits and proof of policy sets 5.2; deviations of the code 13, size of a question 7; typed resource attributes 4.1, path 2.1, reasons 3.4, halt orders, reading and rejecting policy sets, purposes of components 6, errors 9; rights freshness per data class in the catalogue, ADR-0035; operator feature switches, ADR-0028; requester claim and external agents, run 02; external requesters, ADR-0027; team absences, ADR-0026; action type packages, ADR-0023; cross-area organisation-wide reads, ADR-0024) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k03-decision.openapi.yaml`](../../../contracts/k03-decision.openapi.yaml) with [`k03-decision.schemas.yaml`](../../../contracts/k03-decision.schemas.yaml), [`k03-errors.yaml`](../../../contracts/k03-errors.yaml), [`decision.proto`](../../../contracts/proto/mycelvion/k03/v1/decision.proto), [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema), [`k03-catalogues.yaml`](../../../contracts/k03-catalogues.yaml), [`k03-events.asyncapi.yaml`](../../../contracts/k03-events.asyncapi.yaml); policy sets and test cases in [`contracts/k03-policies/`](../../../contracts/k03-policies/); evidence types `f.access`, `k03.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  X[Crossings K09, K10, K11<br/>K01, K05, K12, K19] -- REST / gRPC, token aud k03 --> D[Decision service<br/>Go, ≥ 3 instances]
  D --> E[Evaluator<br/>cedar-go, in process]
  D --> FC[Facts cache]
  FC <-- facts, revocations --> K02[K02 identity]
  FC <-- admission --> K04[K04 registry]
  D <-- halt state --> K14[K14 kill switch]
  D -->|f.access, k03.decision.batch| K13[K13 evidence chain]
  A[Policy administration] --> PS[(Policy sets and catalogues<br/>PostgreSQL)]
  A -->|sign| K18[K18 key service]
  A -->|k03.policy-set| K13
  PS --> D
```

| Building block | Task | Technology |
|---|---|---|
| Decision service | Fixed order of checks (3.1), REST and gRPC, batches | Go |
| Evaluator | Evaluates the combined policy set against request, entities and context | `cedar-go` 1.x (Apache-2.0), in process |
| Facts cache | Principals, groups, agents, delegations and steps of plans from K02; admissions from K04; invalidated by events | In memory per instance, facts of K02 ≤ 10 s, admissions ≤ 60 s |
| Policy administration | Propose, validate, test, approve, shadow, activate, roll back | Go; same binary, own deployment |
| Store | Policy set versions, catalogues, approvals | PostgreSQL (CloudNativePG), own database |

**Language (ADR-0001):** Go. `cedar-go` evaluates in process, without a sidecar or network hop, which matters for per-hit checks. The Rust reference implementation of Cedar (`cedar-policy-cli`) is used in CI to validate policy sets and to run the same test cases against both implementations (differential test, see 10).

**Why Cedar and not OPA/Rego here (K03-D1):** Cedar's semantics are exactly I-05 (any `forbid` wins, nothing permitted means deny), its schema rejects policies that refer to unknown attributes before they go live, and its policies are short enough for an area administrator to read. OPA/Rego stays the evaluator for the K11 rulebook (O-01), where content rules need a general language. The platform therefore has two policy languages, one per kind of question; this was confirmed on 14 Dec 2026 (L03-4).

---

## 2. Request and result

The **subject** of a decision always comes from the verified access token (audience `k03`): `sub` is the principal, `act` the agent (and intermediary), `del` the delegation, `area` the area. The calling crossing exchanged the user's or agent's token for one with audience `k03` (K02 LLD 5.4), so scope and delegation are carried unchanged. The request body names only **action** and **resource**, plus a few context values (data class, amount, second person, type of a package action, session flags, channel, task grant). Purpose and run come from the mandatory headers.

| Element | Source |
|---|---|
| Principal | Token `sub` → K02 facts → Cedar `Person`, `Service` or `ServiceAccount` |
| Agent | The agent in the token's `act` → K02 facts, K04 admission → context `agent` |
| Intermediary | The outermost `act`, if it is a component, e.g. the assistant → context `intermediary`. Alone it changes no step, only rules can look at it |
| Instructing person | Token `ins` (service accounts only) → K02 facts → context `instructed_by` |
| Delegation | Token `del` → K02 facts → context `delegation` |
| Area | Token `area` → context `area` |
| External requester | Token `req` → K02 `ExternalParty` facts (level, channel, reference, domain) → context `requester` (ADR-0027); a token with `req` whose subject is not a service account marked `external` is refused |
| Purpose | Header `Mycelvion-Purpose` → catalogue → context `purpose` (entity) |
| Path | Derived from the purpose and the calling component (2.1) |
| Action | Body; must exist in the schema for this kind of principal and resource |
| Resource | Body: type, ID and the attributes the caller knows from its own records (4.1), e.g. those K09 indexed for a document |
| Data class | Body: the highest of the inputs; if it is missing, that of the resource. `model.use` without it is denied |
| Session flags | Body: the header `Mycelvion-Session` that the crossing received from the session proxy (K06 LLD 4) |
| Channel | Body, if the caller knows it; no shipped rule uses it |

**Nothing unknown is overlooked.** An attribute the entity does not have, a missing mandatory attribute, a value of another kind and an unknown member of the request end with `k03.invalid.request`, for a batch as a whole. Each of them could be the one that restricts, e.g. a document without its area would escape the rule that keeps areas apart.

The result is `allow` or `deny` with the policy version and the determining rule IDs. **A denial is a normal answer (HTTP 200), not an error**, so the caller cannot distinguish "no right" from "no such resource". A failing dependency is a **halt** (HTTP 503, `k03.halted.<reason>`), never a denial and never an allow.

### 2.1 Path

Rules see the path (F, W, H or L) of a decision. K11 and K19 always ask on path H: under a purpose without it `baseline.purpose.path` denies, so nothing acts under a purpose meant for reading. For all others a purpose with a single path determines it. With several, the calling component does:

| Caller | Path |
|---|---|
| K12 | `l` |
| K07 | `h` |
| K02, K04, K14, K17, K18 | `w` |
| All others | `f` |

If the purpose does not have the path of the caller, its first one counts. Agents read through K09 and use models through K10 on path H, because `act-on-behalf` has no other.

---

## 3. Fixed order of checks

### 3.1 Steps

Every decision runs these steps in this order. The first failing step ends the decision with deny (or halt), and its number is recorded in the evidence entry, with the ID of the decision.

| Step | Name | Check | On failure |
|---|---|---|---|
| 1 | Context | Token valid (signature, `aud=k03`, DPoP, revocation list), purpose in catalogue, area set, action known | deny (`invalid` for malformed requests, `forbidden.identity` for an invalid token) |
| 2 | Halt | K14 state for installation, area, agent, action type, tool; not for `halt.order` and `halt.release`, because ending a halt needs this decision | halt (503) |
| 3 | Principal | K02 facts: principal `active`, token `iat` ≥ `revoked_before`; a requester from outside only with a service account marked `external` | deny |
| 4 | Delegation | Only if `act` names an agent or the principal is a service account, which acts through its agent only. In this order: agent and running instance, delegation (3.5), **scopes cover action and resource** (3.2), **open step of a signed plan** (3.6), effective autonomy (3.3) | deny |
| 5 | Admission | Only for agents and models: K04 admits the agent in the version that runs, for the data class, the model and the action type of the question (3.5), and the model itself, both in the area of the token | deny |
| 6 | Policies | Cedar evaluation of baseline, default and area policy sets with principal = **person** and the agent in the context; for the five actions about policy sets and halts of baseline and default only (5.1) | deny if a `forbid` matches or no `permit` matches |
| 7 | Evidence | K13 accepts `f.access` or `k03.decision.batch` | halt (503) |

Steps 1–5 are code, not policy: they cannot be switched off by a policy set. Step 6 evaluates the person's rights, so the agent's effective right is the intersection of the person's right (step 6), the delegation (step 4) and the admission (step 5), as I-16 requires. Baseline forbids in step 6 repeat the most important code checks (inactive principal, agent without delegation), so a defect in one layer does not open access alone.

### 3.2 Delegation scope

A delegation scope (K02) has the form `<mode>:<resource>` with the modes `read`, `write`, `change`, `delete` and `disclose` (ADR-0022). It covers a request if:

- the request's mode matches exactly; modes are Cedar parent actions, and every action type of `k11.action-types.v1` declares one (stage 1: all typed actions are under `write`; change and delete types come with the stage 2 catalogue); `read` never covers `disclose`, and `write` never covers `change` or `delete`, and
- the resource pattern matches one of the closed list below.

`personal.read` and `model.use` count as `read`, `personal.write` as `write` and `agent.request` as `disclose`. All other actions have no mode, e.g. approvals, administration and halts: no scope covers them, so no agent can do them for anybody, whatever a policy set says.

**Two lists have to cover a request:** the scopes of the delegation, as K02 knows them now, and those of the token, which K02 narrows to what the step needs (K02 LLD part 2, 4.1).

| Pattern | Covers |
|---|---|
| `knowledge` | every `Document` and `KnowledgeSpace` in the area |
| `space/<id>` | one knowledge space, and every `Document` whose source belongs to it (`space`, 4.1) |
| `model` | every `Model` |
| `personal/self` | the principal's own personal store |
| `target/<kind>` | every target of that kind in the area, also other people's |
| `mailbox/self`, `calendar/self`, `files/self` | the principal's own mailbox, calendar or files (`Target` of that kind with `owner` = principal) |
| `calendar/free-busy`, `directory`, `places` | the organisation-wide reads of free/busy times, the address book and rooms (`Target` kinds `calendar.free-busy`, `directory`, `places`) |
| `ticket/self` | ticket systems of the area (`Target` kind `ticket`); the requester is always the principal. K11 opens no ticket until it can tell the ticket system who that is (K11 LLD 10) |
| `<kind>/self`, `<kind>/team`, `<kind>/requester` | registered by an admitted action type package for its own kinds (ADR-0023): own records; the records of the people whose manager is the principal according to K02 (ADR-0026); `disclose` only about the requester. K03 does not know whom an answer is about: K01 withholds what is about others (K02 LLD part 2, 4.2) |

`agent.request` goes with every scope of the mode `disclose`. The scopes say what the request may tell the other agent, and K01 compares them with its content.

Patterns are a closed list, published in the `scope_patterns` section of [`k03-catalogues.yaml`](../../../contracts/k03-catalogues.yaml); a new pattern is a minor change of that catalogue. Free wildcards (`*:*`) are refused when a delegation is created (K02 validates against this list via `GET /v1/catalogues`).

### 3.3 Autonomy

The effective autonomy is the lowest of four: that of the delegation, that of the token, the ceiling of the agent at K02 and that of its admission at K04. A word K03 does not know counts as the lowest. The result enters the context as `assist`, `supervised` or `unattended` (or `person` without an agent). The baseline forbids `execute` actions at `assist`. Whether `supervised` requires an approval per action is a rulebook question (K11); K03 only decides whether the action may happen at all.

### 3.4 Reasons

A denial names its step and one code of this closed list, in the answer and in `f.access`. The codes are for the evidence and the log of the crossing; people and agents never see them.

| Step | Codes |
|---|---|
| 1 | `purpose_unknown` (also every `system.*` purpose), `action_unknown`, `action_not_applicable` |
| 3 | `principal_unknown`, `principal_inactive`, `principal_revoked`, `requester_not_front` |
| 4 | `agent_unknown` (also a service account without an agent), `agent_inactive` (suspended or retired, its instance does not run, or its tokens were cut off), `agent_other_area`, `responsible_inactive`, `review_overdue` (of the agent or of the delegation), `delegation_unknown`, `delegation_inactive`, `delegation_mismatch` (3.5), `requester_unknown`, `scope_not_covered` (3.2), `step_missing`, `step_mismatch` (3.6) |
| 5 | `agent_not_admitted` (3.5), `model_not_admitted` (not in this area, not for this data class, or no data class given) |
| 6 | `rule_forbids` with the rules that forbid, `no_permit`, `rule_error` with the rule that could not be evaluated |

### 3.5 What K03 asks about an agent

K03 asks K02 (`/v1/facts`) two questions at the same time. A part of an answer that does not belong to whom it is asked about is missing (K02 LLD 3.5), and that is a denial, not a failure.

| Question | Answer |
|---|---|
| About the agent, with the instance of the token (`act.rt`) | State, area, autonomy ceiling, what blocks it, its service account, its entry in the registry; the instance with the hash of its manifest and, if it is a personal one, its person |
| About the principal, with delegation, step and requester of the token | The delegation with agent, area, scopes, mode, autonomy and state; whether the step is open, and what was signed for it; the external party |

- **K02 decides** whether something blocks an agent (nobody answers for it, a review is overdue) and whether a step is open. K03 takes the answer and calculates with no deadline of K02.
- **Who belongs together** (`delegation_mismatch`): the delegation is for this agent in this area; a personal instance acts for its person only; an organisational agent acts for its service account only, and a service account through its own agent only.
- **K04 has admitted one version.** The hash of the manifest of the admission in force must be that of the running instance. Data classes, models and action types of the question must be among the limits of the admission. As soon as another version is admitted, instances of the old one are denied (L03-13).
- **Limits that others compare:** the tools of an admission are for K11, its contacts for K01, and the limits of steps, time and sessions for K06.
- **Service accounts:** the person who instructs the agent must be in the user group of the account. That is a rule of the baseline (`baseline.service-account.instructor`), and for a front agent the instructing person is the owner of the account.

### 3.6 Steps of a plan

An agent acts by a signed task plan (ADR-0020). The token names the plan and the step, and K02 says what was signed. The action must belong to the kind of the step:

| Kind of step | Actions |
|---|---|
| `read` | `read`, `personal.read` |
| `deliver` | `read` |
| `model_call` | `model.use` |
| `ask` (the agent asks the assistant) | `read`, `personal.read`, `model.use` |
| `disclose` | `disclose`, `agent.request` |
| `write` | exactly the action type of the step, on exactly its target |

- **Other targets** are compared by the component that consumes the token of the step (K02 LLD part 2, 5): K09, K10 and K01 know what the target means, K03 sees only the resources that come of it.
- **In a step `ask`** the assistant chooses the model itself. So `model.use` needs no scope there, and the model need not be one of those of the agent. It must be admitted for the data class like every other.
- **Before a plan is signed** K02 asks K03 about each of its steps (7). No step exists then, so a question of K02 is not compared with one. Everything else is checked as it will be later.

---

## 4. Entity model

The Cedar schema [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema) is the contract between K03 and everyone who writes policies. It defines:

| Kind | Entities |
|---|---|
| Principals | `Person` (member of `Group`s), `Service`, `ServiceAccount` (organisational agents, with `owner`, `deputy`, `users`; the instructing person is `context.instructed_by`, ADR-0025) |
| Context entities | `Agent`, `ExternalAgent` (allow-listed outside agent, resource of `agent.request`), `Purpose`, `Area`, `ExternalParty` (the external requester of a front agent session, with `level` and `reference`, ADR-0027) |
| Resources | `Document`, `KnowledgeSpace`, `PersonalStore`, `Model`, `ModelCatalogue`, `Target` (with `kind` and optional `owner`; kinds `mailbox`, `calendar`, `files`, `calendar.free-busy`, `directory`, `places`, `ticket` or a system kind), `Agent` and `ExternalAgent` (for `agent.request`), `Group` (for `notify.broadcast` and `task.complete`), `RegistryEntry`, `Feature`, `Secret`, `KnowledgeScope`, `HaltScope`, `PolicySet`, `RuleSet`, `AuditScope`, `CostScope`, `IdentityScope`, `QualityScope`, `PrivacyScope`, `Incident`, `IncidentRules` |
| Actions | the access modes `read`, `write`, `change`, `delete`, `disclose` (ADR-0022), `agent.request`, `notify.broadcast` (K07 campaigns, on a `Group`), `task.complete` (a task that a workflow has for the members of a group, on a `Group`, K07 LLD 3), `personal.read`, `personal.write`, `model.use`, `model.manage` (K10 LLD 5.1), the typed action types of K11 as members of their mode and of `execute` or `approve` (stage 1: `mail.send`, `file.write`, `calendar.write`, `ticket.create`, `payment.create`, `payment.approve`), `action.approve` (a person decides an action that a rule referred, K11 LLD 3.4), `rule.read`, `rule.manage`, `rule.approve` (rule documents, K11 LLD 3.2), `policy.read`, `policy.manage`, `policy.approve`, `audit.read`, `registry.read`, `registry.manage`, `registry.admit`, `feature.manage` (operator feature switches on `Feature::"<feature>@<area>"`, ADR-0028), `secret.manage` (ADR-0038), `knowledge.manage` (sources and knowledge spaces, K09 LLD 2), `cost.read`, `cost.manage` (K16 LLD 4), `identity.read`, `identity.manage`, `identity.approve` (agents, delegations and service accounts of others, K02 LLD part 5, 4), `quality.read`, `quality.manage` (K15 LLD 4), `privacy.read` (how data is processed, K17 LLD 4), `privacy.manage` (data requests of others, K17 LLD 3.3), `pilot.manage` (K17 LLD 5), `legal-hold.read`, `legal-hold.manage` (K17 LLD 3.1), `incident.read`, `incident.manage` (K21 LLD 2), `halt.order`, `halt.release` (K14 LLD 3) |

**Organisation-wide rights** (ADR-0022) are rights of people that the customer's IDM and target systems give everyone, such as reading the address book or other people's free/busy times. They are `permit` rules of the default tier (`default.org.*`: address book, free/busy, rooms, opening a ticket as requester), which an area administrator can disable. **Own resources** work the same way: `default.own.write`, `default.own.change` and `default.own.delete` let a person create, change and delete in their own mailbox, calendar and files, and so an agent under a delegation for `calendar/self` and the like. An agent uses them only when the person's delegation names the scope (e.g. `read:calendar/free-busy`); the crossing reads with its own credential, narrowed to that purpose.

**Agents are not principals.** Policies cannot grant anything to an agent; they can only forbid things when an agent is in the context (e.g. `context has agent && context.autonomy == "unattended"`).

**Relationships (K03-D4):** group membership comes from K02 (SCIM and reconciler, transitively resolved, so `principal in Group::"…"` also covers nested groups; groups are identified by the IDM's object id, K02 LLD 6.3; a role such as `policy-admins` counts as a group in the areas where the person has it, K02 LLD 3.4); document readers come from K09's index (source rights taken over in W1) and are passed with each hit. No separate relationship store in stage 1. If customers need relationships that neither the IDM nor the sources hold (e.g. "manager of", "member of project X"), OpenFGA is the candidate (L03-1).

### 4.1 Resources in a question

The caller sends the attributes of the entity by their name in the schema. People are named by their pseudonym, groups and areas by their ID. K03 adds only facts about people (K02), also about others a rule looks at, e.g. the owner's manager. Where the ID repeats an attribute (`PersonalStore`, `Feature`, `Secret`, `AuditScope`, `CostScope`, `IdentityScope`, `PrivacyScope`, `RuleSet`; `HaltScope`, `KnowledgeScope` and `ModelCatalogue` when they name an area), both must agree, because the evidence names only the ID.

| Type | ID | Mandatory attributes | Optional | Asked by |
|---|---|---|---|---|
| `Document` | K09 object ID | `area`, `data_class`, `source`, `readers`, `reader_persons` | `owner`, `space` (of its source, if that belongs to one) | K09 |
| `KnowledgeSpace` | Space ID | `area`, `data_class`, `writers` | | K09, K12 |
| `KnowledgeScope` | `source/<id>` or `space/<id>`; `area/<area>` for the reports about the use of knowledge | `area` | | K09, K12 |
| `PersonalStore` | Pseudonym of the person | `owner` | | K12 |
| `Model` | Model ID | `data_classes`, `location` | | K10 |
| `ModelCatalogue` | `installation` (providers and models) or `area/<area>` (its routing rules) | | `area` | K10 |
| `Target` | ID of the target in the crossing; `workflow:<name>` for a workflow | `area`, `data_class`, `kind` | `owner`, `reference` | K02, K07, K09, K11 |
| `Group` | IDM object ID | `area` | | K07 |
| `Agent` | Pseudonym | `area`, `state`, `autonomy_ceiling`, `risk_class` | `person`, `listed` (without it nobody may ask the agent for something) | K01, K02, K04 |
| `ExternalAgent` | ID of the allow-list entry | `area`, `domain`, `state` | | K01, K02, K04 |
| `RegistryEntry` | Entry ID | `area`, `kind`, `risk_class`, `owner` | `responsible` | K01, K04 |
| `Feature` | `<feature>@<area>` | `area` | | K18 |
| `Secret` | `<owner>/<name>` | `owner` (workload name) | | K18 |
| `HaltScope` | `<scope>` or `<scope>/<target>` | `scope` | `area` | K14 |
| `PolicySet` | Name of the set | `area` | | K03 itself |
| `RuleSet` | Area ID | `area` | | K11 |
| `AuditScope` | Area ID | `area` | | K13, K17 |
| `CostScope` | Area ID | `area` | | K16 |
| `IdentityScope` | Area ID | `area` | | K02 |
| `QualityScope` | Area ID | `area` | | K15 |
| `PrivacyScope` | Area ID | `area` | | K17 |
| `Incident` | ID of the incident or obligation | `area`, `owners` | | K21 |
| `IncidentRules` | `installation` | | | K21 |

### 4.2 New action types

New product action types are added with K11's action catalogue (stage 2); each needs a schema version and is a minor contract change. Installation types from action type packages (ADR-0023) use the fixed actions `package.write`, `package.change` and `package.delete` with `context.action_type`; policies may name the type, e.g. `context has action_type && context.action_type == "hr.leave-request"`.

---

## 5. Policy sets

### 5.1 Tiers

| Tier | Content | Who changes it | Can be weakened? |
|---|---|---|---|
| **Baseline** | Only `forbid` rules: external requester levels (ADR-0027), areas (I-15, with the one organisation-wide exception of ADR-0024 for `directory`, `calendar.free-busy` and `agent.request`), inactive principals and agents, agent without delegation (I-16), purpose and data class (I-04, I-19), personal store (I-13), approvals and tasks of workflows only by people (I-06), no `execute` at `assist`, four-eyes for the approval of policies, rule documents, referred actions, service accounts and new owners of agents, no administration (policies, rules, features, secrets, models, knowledge, agents, data protection, pilot mode), access to costs, quality runs or incidents, halt or release by agents | INIDIN, signed with the product release | No; Cedar's `forbid` wins over every `permit` |
| **Default** | `permit` rules for source rights, own personal store, model use, space writers, own mailbox, calendar and files (read, write, change, delete, disclose), organisation-wide reads and tickets (`default.org.*`), decisions about actions that a rule refers to a person (group `action-approvers`), tasks of a workflow for a group by its members, and administration by the groups the operator fills in its IDM: `policy-admins`, `rule-admins`, `auditors`, `halt-operators`, `halt-installation`, `feature-admins`, `secret-admins`, `knowledge-admins`, `cost-admins`, `area-admins`, `quality-admins`, `privacy-officers`, `legal-hold-officers`, `reviewers` (they only read the configuration, K17 LLD 4), `incident-admins`, `registry-admins`, `model-admins` | INIDIN, shipped | A customer can disable single rules per area (`disabled_defaults` of an area set), but not those about policy sets and halts |
| **Area** | Customer rules per area: roles (e.g. `payment.approve`, O-02), additional forbids | Area administrators, with a second person | Only by a new version |

Files: [`baseline.cedar`](../../../contracts/k03-policies/baseline.cedar), [`default.cedar`](../../../contracts/k03-policies/default.cedar), and an example area set [`example-area-finance.cedar`](../../../contracts/k03-policies/example-area-finance.cedar) that shows how the role `payment.approve` from the Actarius rulebook moves to K03 (O-02). Every policy carries `@id` and `@reason`; the ID is what appears in decisions and evidence. An annotation K03 does not know is refused: a misspelt `@feature` would otherwise be a rule that applies although its feature is off. The ID of a policy in an area set begins with the name of the set and a dot, so no two sets collide and nobody passes a rule off as one of the baseline. An area set applies only in its area, whatever its rules say: K03 combines the policies per area.

**Only the shipped rules decide who administers policy sets, and who stops and releases:** `policy.read`, `policy.manage`, `policy.approve`, `halt.order` and `halt.release`. What an area set says or disables does not count in a question about them, and K03 refuses a proposal with a rule that names one of them in its scope, or that disables a default rule which does; `default.review.reviewers-read` is one of these. A rule about all actions is allowed, but does not count for these five. A decision about them therefore names the policy version of the shipped rules. The operator decides who these people are, per area, with the groups of its IDM (K02 LLD 3.4). There are two reasons:

- No set can lock out the people who would have to correct it, and none lets others in.
- An instance can answer these questions also while it does not know the rules of an area or may not use them (5.3, 5.4). That holds for one that has just started as well: rules that are not proven halt their area, not the start. So an area that halts can be put right through K03, and two people can release the installation after a loss of evidence (K13 LLD 6.1). Halts of K14 still apply to `policy.*` (3.1).

**Feature-bound rules (ADR-0028):** a `permit` rule may carry `@feature("<feature>")` with a feature that K03 enforces according to the K18 feature catalogue (e.g. `default.team.absence-read` with `people.manager-absence-read`). K03 refuses a proposal with any other, because K18 would never tell it that such a feature is on. For every question K03 leaves out the rules whose feature is off in the area at that moment; a feature whose state is unknown is off. So a switch counts from the next question on. Only `permit` rules are feature-bound, so switching off can only narrow. Hard limits are `forbid` rules in the baseline and never carry `@feature`. The rule `default.feature.admins-manage` lets the group `feature-admins` of the area switch features; `baseline.admin.no-agent` keeps agents out.

### 5.2 Lifecycle

```mermaid
stateDiagram-v2
  [*] --> proposed: propose (schema valid, tests pass)
  proposed --> approved: second person approves
  proposed --> rejected
  approved --> rejected
  shadow --> rejected
  approved --> shadow: activation mode shadow
  approved --> active: activation mode active
  shadow --> active
  active --> superseded: newer version active
  superseded --> active: rollback
```

1. **Propose:** an area administrator submits Cedar text and test cases. K03 validates against the schema (strict mode), runs the test cases of this set and those in which a rule of the baseline denies, both against the combination that would apply in the area, and refuses the proposal if any fails (`k03.invalid.policy_set`). Cases of the default tier are left out, because an area may narrow it. So are other sets of the area that contradict the evidence chain (5.4). The proposer sees the details, at most 50 (this is the only place where K03 explains a denial to a non-reviewer).
   - The names `baseline` and `default` and what begins with them and a dot belong to the shipped sets. A name belongs to one area for good.
   - The cases of the contract and their entities are part of the program. A proposal can add entities for its own cases, but not change a shipped one, because a reader would not expect it.
   - A test case names the operator features that are on for it; all others are off. So a set shows what its feature-bound rules do in both states.
   - In one area at most 200 rules can permit and 200 can forbid, with every feature on: an evidence entry names every determining rule and has room for so many (K13 LLD 2.2).
2. **Approve:** a second person with `policy.approve` on the area, not the proposer, reads the version (`getPolicySet`) and approves with a justification. They can reject it as well, and the proposer can withdraw it, as long as it is not active. If the proposal is marked `co_determination` (monitoring of employees; customer side, e.g. works council), the installation can require an additional approval role.
3. **Shadow (recommended):** the new version is evaluated next to the active one without effect; the shadow report counts newly allowed and newly denied decisions per action and rule, without resource names.
   - Every instance compares after the answer has left, one question at a time, so an answer neither waits for the shadow version nor depends on it. Only what reaches step 6 is compared: the steps before do not depend on policies.
   - At most 2,000 resources wait for their comparison in an instance. What is more, and questions for which K02 does not answer about a person whom only the shadow version looks for, are counted as skipped. A report with many skipped decisions says little.
   - The instances look for shadow versions every 5 s and add their numbers to the report as often. They need no agreement about it (5.3). Other sets of the area and operator features can change meanwhile: each version is always compared with the rules in force at that moment and with the same features on, so every difference comes from this version alone.
   - A set has one version in shadow mode at a time, and it must be based on the active one. Its report stays when it becomes active or is rejected, until the next version of the set goes into shadow mode.
4. **Activate:** the checks of step 1 run again, because other sets of the area may have changed. When every running instance has loaded the new combination (5.3), K03 signs the version (K18, key `k03.policy`), writes `k03.policy-set` to K13, and only then switches. A version can only replace the active version it was based on (`k03.conflict.version`). The combined **policy version** of an area is `<baseline>.<default>.<hash over the rules in force there>`; every decision names it, except those of 5.1, which have that of the shipped rules. The hash covers the sets and the rules that are left out, so the version also changes when a feature is switched that a rule belongs to. K03 signs the canonical JSON (RFC 8785) of set, area, version and hash, and every instance checks that signature before it uses the rules (5.4).
5. **Rollback:** a version that was in force before comes back by the same step with mode `rollback`, under the same conditions and with a new signature.

**Rights and proof.** K03 asks itself (3.1) whether somebody may read, propose, approve or reject, so these questions are in the evidence like any other. Whether a version exists is only said to somebody who has the right in its area. Every step is in the evidence chain before it is stored. The entry and the event name the policy version after the step, unless the instance is not certain of it: while the area halts (5.4), or while it is behind the others itself (5.3). If the store fails in between, the chain has a step that did not take place, never the reverse. That matters only for a switch, so an entry of its own says how each one has ended (5.4).

**Rules of a service account.** The rights of a service account come from the version of an area policy set that it names (K02 LLD part 3). Before K02 makes the account active, it asks on its own account whether this version is in force, and in which area (`policySetState`). It learns neither the rules nor who proposed and approved them.

Policy sets are also kept in the installation's GitOps repository (ADR-0017); the API and Git are reconciled, with Git as the record and the API as the approval path.

### 5.3 How the instances agree

Each instance decides from memory, so all of them have to change the rules together. They meet in the policy store. One row, which every meeting locks, has the **generation** (how often the rules of an area have changed) and the version that is being **prepared**. Each instance has a row that says which generation it decides with, what it has prepared, and when it was last seen. So joining, loading, switching and leaving come one after the other.

1. Every instance looks at the plan once a second, and every 100 ms while a version is being prepared. It loads that version beside the rules in force, without any effect, and says so.
2. When all have said so, K03 signs the version. One transaction then makes sure that nobody is missing, writes the evidence, changes the states and raises the generation. If an instance is still missing after 10 s, nothing changes (`k03.halted.policy_version`). One version is prepared at a time (`k03.conflict.state`).
3. Each instance takes over the rules of the new generation and says so. As soon as nobody is behind, the event leaves, and whoever activated the version gets the answer. Events about other steps do not wait and can overtake it.

| An instance that | does |
|---|---|
| cannot read the version that is being prepared | not say that it is prepared, so nothing changes; its log has the reason |
| has no contact with the store | decide for another 4.5 minutes and then halt. The others wait five minutes for it and then change the rules without it |
| has prepared a version and then loses contact | halt after 5 s, because the rules can change without its knowledge |
| knows that the rules have changed, but cannot load them | halt at once |
| finds in one area that the store contradicts the evidence chain, or a version without a valid signature of K03 | halt this area and go on in the others (5.4). All instances find the same, so nothing waits |
| gets no answer of K18 about a signature it has not checked yet, or cannot read the rules of an area | halt this area as well, go on in the others, and try again every second. The event waits |
| starts | load and check all areas before it joins. An area whose rules are not proven halts and does not hinder it. As long as K13 or K18 does not answer, it waits. When its release cannot read proven rules, it does not start: the instances of the release before can, and go on |
| ends | leave, so nobody waits for it |

After a switch an instance therefore decides by the old rules for normally less than a second and never longer than 5 s. If an instance says nothing in this time, the answer to the activation leaves nevertheless, because that instance has stopped deciding, and only the event waits. So whoever has the answer can rely on the new rules, whichever instance decides next. K03 does not go back to other rules by itself: people put an area right that halts (5.4).

### 5.4 The store and the evidence chain

The signature of a version stays valid when a newer one replaces it, and approvals are only words in the database. So whoever can write there could put an older version back, or approve one alone; and after a restore the store is an older copy. Therefore the store only keeps the texts. **Which version of a set is in force, and that two people stand behind it, says the evidence chain.** K03 reads its entries `k03.policy-set` back on its own account (purpose `system.policy-sets`).

- **Steps of people.** `proposed`, `approved` and `rejected` name person, area and the hash of the rules. A version counts as approved when somebody other than its proposer has approved the same hash, and nobody has rejected it since.
- **Switches.** `active` and `rollback` stand in the chain before the rules change, and the change can still fail. Afterwards K03 writes `in_force`: which version holds now, and to which switch this belongs (`switch_ref`). All instances write the same entry with the same key, in the run of the switch and without a person, so it is there once. Until then, normally for less than a second, both versions count as possible.

The chain does not have the signature of a version, so K03 checks that in the store, each time it compares both. For this it gets its keys from K18 once per comparison, for all versions together, and nothing else waits meanwhile. If it does not know the key of a signature, it reads the keys once more: after an emergency rotation K18 signs at once with a new key (K18 LLD 4.7). Only a key that is missing then as well does not count. A signature that was valid the last time counts on while K18 does not answer.

An instance compares both when it starts, before it takes over rules of another generation, and once a minute, but later while it is prepared for a new version (5.3): the comparison can take longer than the 5 s for which its rules count then. A preparation lasts 30 s at most, so 90 s after the last comparison the instance compares in any case, whatever the store says about a preparation. It takes the entries that have been added, then the versions in force, then the entries again. A switch locks the plan (5.3) before it writes its entry, and whoever reads the versions waits for this lock. So if the second look finds no new switch, the versions show how every switch in the chain has ended, and no clock matters. Otherwise the instance looks again.

| Result | Behaviour |
|---|---|
| Both agree | The rules count. A switch without `in_force` gets it |
| Another version is in force, a set is missing or belongs to another area, or a version has other rules or no approval | The area halts on every instance (`k03.halted.consistency`), also while the right rules are still in memory: nobody knows what else was changed. K03 answers there only what the shipped rules decide alone (5.1). The other areas go on, instances can start, and events leave |
| A version in force has no signature of K03, a wrong one, or one with a key that was locked after a halt (K18 LLD 4.7) | The same. After such a halt, this concerns every area with a set of its own, a minute or two later |
| K18 does not answer about a new signature | Nobody knows whether it is valid: the area halts (`k03.halted.policy_version`; the log names K18), and an instance that starts waits |
| K13 has lost entries and begun a new epoch (K13 LLD 6.1) | K03 reads what is left of all epochs, in their order, and forgets what it has seen before. So a version whose steps are left stays in force, and every instance finds the same as one that starts. If the steps to the version in the store are lost, the area halts like any other that contradicts the chain. **What the store has lost as well, nobody sees** (below) |
| K13 does not answer | An instance with rules of an older generation halts, and none starts. Otherwise the rules from the last comparison go on, and the health report says that nobody compares |

**After a loss people have to look.** If the store comes from the same backup as the chain, both fit together, although something is missing in both: a version that took a right away, its activation, a rejection. Then the version before decides, and a version that was rejected counts as approved and can be activated. K03 cannot see that from the store and the chain. Therefore:

- Every instance writes a warning into its log, at its start and when it learns of a new epoch: area, set, version and epoch of each version in force that people have put there before the loss. That ends for a set when people put a version into force in the new epoch. A set that was lost completely is not named, because nothing knows it any more.
- The policy administrators of every area compare the versions in force, and those that are approved, with what they know, **at once after two people have released the halt** that follows the new epoch (K13 LLD 6.1). They cannot do it before, because nobody can look at policy sets during a halt; until they have done it, the versions of the store count ([Restore from a backup](../../operations/restore.md), step 10). A version that is missing they propose again; one that was rejected they reject again.

Before K03 read all epochs, every area with a set of its own halted after a loss, also when nothing of it was lost. Whether they should halt again until people have confirmed the versions is open (L03-21).

If the chain ends between a switch and its `in_force`, the version before the switch and the one after it can both be the right one until the next comparison. It takes the one in the store and says so in the chain.

- Before a version comes into force, comes back or goes into shadow mode, the chain must know it as approved. The database alone is not enough.
- A number that stands in the chain is not given again, even if the store has lost its version.
- K02 does not learn the state of a version whose area halts (`policySetState`).

**The way back.** Somebody has to find out what happened (threat T-15 in the [threat model for administrators](../../operations/threat-model-administrators.md)). K03 does not repair the store by itself, but the policy administrators of the area can do it through K03, with every step in the evidence chain:

1. The list of policy sets says which ones are wrong and what the chain has instead (`disputed`): on the version in force in the store and on the one in force in the chain. If the store has lost the latter, it is in the list nevertheless, active and with its hash.
2. If the store still has the right version, an administrator brings it back (mode `rollback`). Otherwise one proposes the rules again as a new version, and a second one approves it. It is based on the version in force in the chain, also when the store has another one or none (`based_on`); whoever names another one learns the right one.
3. If only the signature is wrong, the version in force cannot come into force once more. A new version with the same rules takes its place and gets a new signature.
4. When several sets are wrong, this goes one set after the other. The others are left out of the checks, and the entries name no `policy_version`, until the last one is right.

**Versions from before 5.1.** A version that came into force before only the shipped rules decided about policy sets and halts can still say something about these. It stays in force without that part, and the health report names it (`rules without effect`). It can neither be activated nor come back by a rollback, because the checks run again (5.2). In that case a new version without that part takes its place.

Or the operator restores the store to what the chain says; at most a minute later the area goes on. Only that helps when the store has a set in another area than the chain: its name belongs to one area for good.

---

## 6. Catalogues

[`k03-catalogues.yaml`](../../../contracts/k03-catalogues.yaml) holds:

- **Data classes:** `public`, `internal`, `confidential`, `restricted`, `personal-special`, ordered by rank. A request's data class is the highest of its inputs; K10 asks `model.use` with it before routing (I-19). Sources' sensitivity labels are mapped (example: Microsoft Purview); content without a label is `confidential`. Each data class also carries the maximum rights age and the live check rule that K09 applies to `taken_over` sources (ADR-0035).
- **Purposes:** `answer-question`, `ingest`, `act-on-behalf`, `learn`, `personal-memory`, `audit`, `compliance-attestation`, `customer-service`, `operations`, each with allowed paths, data classes, whether agents may use it, and a GDPR legal basis reference. The installation may add purposes and narrow existing ones, never widen the shipped defaults.
- **Purposes of components:** `system.*`, for calls that a component makes on its own account, such as following the halt state. They are a closed list, so that no component invents one; the provider decides by the certificate. A question to K03 under one of them is denied (`purpose_unknown`).
- **Delegation scope patterns** (3.2).

Catalogue changes follow the same lifecycle as policy sets (second person, K13 entry `k03.catalogue`, event `k03.catalogue.changed`).

---

## 7. Per-hit decisions for retrieval (I-04)

K09 calls `DecideBatch` (gRPC) with up to 1,000 hits for action `read`, each with its indexed attributes, immediately before releasing them to K05. K03 evaluates every item against the same policy version and facts snapshot and returns one boolean per item. K09 drops denied hits silently, without counts or placeholders (Mnemosarch pattern), and writes its own per-hit `f.retrieval.evidence` entries; K03 writes one `k03.decision.batch` entry with the ID of the batch, which K09's entries name, and a hash over IDs and results, so the two can be matched. The hash is SHA-256 over the canonical JSON (RFC 8785) of the list of `[id, result]` in request order. A question has at most 4 MB; a caller whose hits need more, because very many groups may read them, asks several times.

**Task plans (ADR-0020).** K02 asks K03 for every step of a plan before it is signed (batch decision with the plan's principal, agent, purpose, data class and targets); the decision references go into the plan. At call time the crossing asks again with the step token, so a policy change between signing and use still applies.

With **interactive live retrieval** (On-Behalf-Of), the source has already checked the user's rights; for **scheduled runs** through the crossing's narrowed application permission it has not, and K03's source-rights rules (K09 mapping) decide alone. In both cases K03 checks area, purpose, data class and agent rules, because the source knows none of them.

**Caching:** an `allow` for a read may be reused by the caller for the same principal, actor, purpose, resource and policy version for at most 10 seconds (`valid_until`), and never longer than 10 seconds after K03 loaded the facts behind it, so that both caches together stay below the limit. Typed actions (`execute`, `approve`) are never cached.

---

## 8. Operations

| Item | Value |
|---|---|
| Instances | ≥ 3 (small profile 2), stateless, HPA on CPU and p99 latency |
| Latency target | Single decision p99 ≤ 5 ms without K13 write, ≤ 15 ms with; batch of 200 items p99 ≤ 20 ms |
| Facts | About principals, agents, delegations and steps: loaded on demand from `k02.identity.v1` `/v1/facts`, cached ≤ 10 s, invalidated by `k02.events.v1` revocations at once |
| Admissions | Loaded on demand from `k04.registry.v1` `/v1/check`, cached as long as K04 says, ≤ 60 s, invalidated by `k04.admission.changed` at once. A model without a name that K04 could have registered is not admitted |
| Evidence | Written through K13's gRPC write path; batches of decisions from the same instance are grouped with `WriteBatch` within 5 ms |
| Policies | In memory in every instance. All have loaded a new version before it comes into force, and the event leaves when all decide with it (5.3). An instance that is behind, or cannot know whether it is, answers `503`. Compared with the evidence chain at the start, with every change and once a minute (5.4) |
| Operator features | The state from `k18.features.v1` is asked for every 20 s and after every event `k18.feature` that switches something on; an answer counts for 60 s. What an event switches off is off at once ([go-features](../../../libs/go-features/README.md)) |
| Configuration | GitOps; profile values only |

---

## 9. Failure cases and errors

| Failure | Behaviour |
|---|---|
| K02 unreachable | Cached facts used up to 10 s; then halt for new principals, agents, delegations and steps |
| K04 unreachable | Cached admissions up to 60 s; then halt for agent and model decisions; person-only reads continue |
| K14 unreachable for 30 s | Halt (K14 contract) |
| K13 unreachable | Halt (I-03). An instance that starts waits |
| The policy store contradicts the evidence chain in an area, or has no valid signature of K03 there | This area halts (`halted.consistency`) until people have put it right, the others go on (5.4) |
| Policy store unreachable | Running instances decide by the rules in memory for 4.5 minutes and then halt (`halted.policy_version`), because others could have changed them (5.3). Such an instance still decides who stops and releases when somebody asks it (5.1), but it is not ready (K18 LLD 5.6), because it can do nearly nothing else. When all instances are in this state, that question reaches one only if nothing in front of them keeps calls away from units that are not ready (L03-18). Policy sets can neither be read nor changed |
| K18 unreachable, also when it drops every call | Decisions go on, because signatures that were valid stay so, and a comparison waits for K18 only once, however many sets there are (5.4); no activation; an instance that starts waits, if an area has rules of its own. After 60 s without the state of the operator features all of them are off |
| Instances on different policy versions | Only while they take over new rules: normally less than a second, never longer than 5 s (5.3) |
| Invalid policy reaches activation | Impossible by schema validation and tests; if the evaluator still errors at runtime, the request is denied (`rule_error`) and K15 alerts. Cedar itself would skip the rule and might allow |

Own errors ([`k03-errors.yaml`](../../../contracts/k03-errors.yaml)): `invalid.policy_set`, `conflict.version`, `conflict.state`, `conflict.second_person`, `halted.policy_version`, `halted.consistency`. The others are the shared reasons, e.g. `halted.provider` for K02 and K04, `halted.evidence` for K13, `unavailable.provider` for the policy store. A denial is no error.

---

## 10. Security

- **No reason to the caller:** decisions carry rule IDs for the crossing's evidence, but crossings never pass them to users or agents. Explanations only via `audit.read` or to the person concerned through K17 (10.1).
- **Subject from the token only:** a crossing cannot decide on behalf of a principal it does not hold a token for.
- **Baseline cannot be weakened**, and every policy change needs two people and is evidenced before it takes effect.
- **Nobody is locked out:** no area set changes who administers policy sets and who stops and releases (5.1).
- **The database does not decide:** K03 uses only rules that the evidence chain knows as those in force, with two people behind them (5.4).
- **Agents cannot administer:** baseline forbids `policy.*`, `audit.read`, `feature.manage`, `secret.manage`, `model.manage`, `knowledge.manage`, `cost.*`, `privacy.*`, `pilot.manage`, `legal-hold.*`, `incident.*`, `registry.*`, `halt.order` and `halt.release` with an agent in the context.
- **Least callers:** decisions are open to the crossings and services that need them, catalogues to every component, explanations to K01 and K17, changes of policy sets only to K01 (`x-mycelvion-consumers` per operation).
- **Denials reveal nothing:** same response time class for deny and allow (no early exit visible in latency beyond the step that failed; measured in tests).

### 10.1 Decisions that were made before

`listDecisions` and `explainDecision` read the entries `f.access` of a run back from the evidence chain; K03 keeps no copy of its own. An entry names the step that denied, the reason and the rules. Which steps look at a question follows from its action and from who asked. So an explanation says what happened then: nothing is evaluated again, because rules and facts may have changed since.

| Who | Sees |
|---|---|
| Person concerned | The decisions about their own requests, also those of an agent that acted for them. This needs no right and writes no entry. An agent cannot ask for them: agents never learn reasons (3.4) |
| Reviewer | All decisions of the run, with `audit.read` on the area of their token. This is a decision like every other, so the evidence chain shows who has looked |

- Everybody sees only decisions of the area of their token. One of another area is not found, and whether a decision exists is only said to somebody who may see it.
- An entry that K03 cannot read ends the request with an error. Leaving it out would hide a decision.
- Questions about many resources are not among them: their entry has only a hash of the results, and K09 records every hit itself (7).

---

## 11. Tests

| Level | Content |
|---|---|
| Policy | [`contracts/k03-policies/tests/`](../../../contracts/k03-policies/tests/): schema validation and every case of `cases.tsv` (source rights, purpose and data class, inactive person, cross-area, agent with and without delegation, personal store, model by data class, approval by role, approval by agent, registry four-eyes, rule of two, own calendar and another person's, autonomy `assist`, tickets, rooms, external requesters, administration, models, sources, costs, data requests, legal holds, incidents, halts); runs with `cedar-policy-cli` 4.x via `run.sh`; every proposed set adds its own |
| Differential | `cedar-go` and the Rust reference: the same cases with the same determining rules, the same verdict on policies that do and do not fit the schema, and thousands of made-up questions; any difference fails the build |
| Unit | Order of steps, every reason of steps 3 to 5, scope patterns with modes and resources (3.2), kinds of steps (3.6), autonomy minimum; what only the shipped rules decide, whatever the sets of the area say and also without them (5.1); version switch and loss of contact in simulated time (5.3); every way in which the store can contradict the evidence chain, switches that fail or happen during a comparison, an area that is put right one set after the other (5.4); a loss of entries in the chain, with and without the same loss in the store (5.4); a shadow version that is slow, broken or too much work changes no answer |
| Contract | OpenAPI and gRPC against the implementation |
| Integration | K02 facts and revocation events, also of an agent, its delegation and its step; K09 batches, K13 evidence, K14 halt; two instances that change the rules together; a database that somebody changes while the unit runs, and the people who put the area right |
| Load | Latency targets in 8 with 1,000-item batches |
| Negative | Each step 1–7 failing individually; halt vs deny; stale facts after revocation |

---

## 12. Open points

| No. | Point | Proposal |
|---|---|---|
| L03-1 | Relationships beyond IDM groups and source rights | Stage 1 without a relationship store; evaluate OpenFGA (CNCF incubating) when a customer needs it |
| L03-2 | ~~Second-person approval for standing delegations~~ | Decided 14 Dec 2026: not needed; only the delegating person confirms (K02 LLD 5.5) |
| L03-3 | Approval role for co-determination (customer side) | Optional role per installation; content of the agreement is the customer's |
| L03-4 | ~~Two policy languages~~ | Decided 14 Dec 2026: keep both; Cedar for access decisions in K03, OPA/Rego for content rules in the K11 rulebook (ADR-0017, O-01) |
| L03-5 | Label mapping for sources other than Microsoft Purview (Google Drive labels, others) | Add per connector in the K09 LLD |
| L03-6 | Action catalogue for stage 2 | Grows with K11; each action type becomes a Cedar action under its mode (`write`, `change`, `delete`) or `approve` |
| L03-7 | ~~The entries of K03 do not name the decision~~ | Solved 30 Dec 2026: `f.access` and `k03.decision.batch` have `decision_id`, the batch also `step` and `reason` |
| L03-8 | ~~How a role such as `policy-admins` comes out of a group of the IDM, and in which area it holds~~ | Solved 31 Dec 2026: the configuration of K02 gives groups their roles, per area (K02 LLD 3.4), and K03 counts a role only in a question about its area (4) |
| L03-9 | Changing catalogues in a running installation (6) has no operation in the contract | Add it with the policy administration of catalogues; until then the shipped catalogue applies |
| L03-10 | K08 may block an activation after a regression in shadow (K08 LLD 6.1), but no operation takes its verdict | K08 reports to the approvers; decide with K08 whether K03 waits for it |
| L03-11 | ~~K02 has operations for area administrators, but the schema has no action for them~~ | `identity.read`, `identity.manage` and `identity.approve` on the area, with a default rule for the group `area-admins` (K02 LLD part 5, 4) |
| L03-12 | ~~Nobody compares the policy store with the evidence chain, so somebody who can write to the database could put an older version back or approve one alone~~ | Solved 31 Dec 2026: K03 compares them, and the area halts when they differ (5.4) |
| L03-13 | When another version of an agent is admitted, K03 denies the instances that still run with the old one (3.5), but K06 lets them go on: it ends sessions only when an admission is suspended or in revalidation (K06 LLD 6) | K06 ends them after the current step in this case as well, so nobody runs into the denial |
| L03-14 | ~~A delegation for `space/<id>` covers documents only if K09 names the space of their source (4.1), and K09 does not do that yet~~ | Solved 31 Dec 2026: K09 names it with every document whose source belongs to a space (K09 LLD 4.1) |
| L03-15 | ~~An area that contradicts the evidence chain halts together with its administration, so nobody can bring it back through K03~~ | Solved 31 Dec 2026: in every area only the shipped rules decide about `policy.*` and `halt.*` (5.1), so its administrators put it right (5.4) |
| L03-16 | ~~After a loss K13 begins a new epoch, in which the earlier steps of policy sets do not stand (K13 LLD 6.1). K03 then finds nobody behind its rules, and every area with a set of its own halts~~ | Solved 31 Dec 2026: K03 reads all epochs (5.4). Explanations (10.1) still come only from the current one, because `listDecisions` and `explainDecision` name no epoch |
| L03-17 | During a halt of the installation, and while the state of K14 is unknown, K03 decides only about `halt.order` and `halt.release` (3.1). So nobody can read the incident or the evidence chain, although two people have to judge then whether to release (K21 LLD L21-6) | Decide about `incident.read`, `incident.manage` and `audit.read` during a halt as well: they open no crossing, the baseline keeps agents out, and every decision has its entry. Not decided yet |
| L03-18 | After 4.5 minutes without the policy store no instance is ready (9). Something that sends calls only to instances that are ready would then keep away the question who may release a halt, although K03 could answer it | Whatever distributes the calls sends them to any instance when none is ready; to be decided with the runtime of the installation. The instances go on saying that they are not ready: the alert `UnitNotReady` (K15 LLD) and the health check of a rollout (K18 LLD 6.1) rely on it |
| L03-19 | ~~An instance does not start while the rules of one area have a wrong signature. If all instances start again in this state, nobody can put the area right, order a halt or release one through K03~~ | Solved 31 Dec 2026: only that area halts, as when the store contradicts the evidence chain (5.3, 5.4). A release that cannot read proven rules still does not start, so that the release before goes on; the rollout goes back to it (K18 LLD 6.1) |
| L03-20 | When the key `k03.policy` is halted, every area with a set of its own halts a minute or two later (5.4). The end of that halt does not bring them back, because K18 keeps a signing key locked (K18 LLD 4.7): in each area two people have to put a new version of every set into force | Not decided yet: does it stay like this, or do versions that the evidence chain proves go on and get a new signature? Until then the areas halt |
| L03-21 | After a loss in store and chain alike, a version that people have replaced or rejected can count again, and K03 cannot see it (5.4). It only writes the versions in force into its log. Should every area with a set of its own halt instead until two people have confirmed its versions in the new epoch? | Open. A halt is the safe choice, but it stops every such area after each loss, also when nothing about it was lost, and needs an operation to confirm a version that is in force already |

---

## 13. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| Decisions and evidence over gRPC (1, 7, 8) | REST for both; `decision.proto` stays the target | gRPC and Protobuf are not on the list of ADR-0041. To be decided with measured latency before K09 is built |
| Evidence of several decisions grouped within 5 ms (8) | One call to K13 per decision | Same |
| Receivers ignore unknown members (interface catalogue 2) | K03 refuses them | Each could be the one that restricts (2) |
| Changes of catalogues (6), administration as its own deployment (1) | The shipped catalogues apply; the unit that decides also answers the operations about policy sets | L03-9; one unit is enough for the size of these operations |
| An explanation names the decisions of K16 and K11 in the same run (`related`, ADR-0017) | The member is absent | K03 can read only its own entries; K13 does not show entries to people yet |
