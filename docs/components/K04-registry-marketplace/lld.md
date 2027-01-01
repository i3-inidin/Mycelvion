# K04 Registry and marketplace: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k04-registry.openapi.yaml`](../../../contracts/k04-registry.openapi.yaml) with [`k04-registry.schemas.yaml`](../../../contracts/k04-registry.schemas.yaml), [`k04-manifest.schema.yaml`](../../../contracts/k04-manifest.schema.yaml), [`k04-events.asyncapi.yaml`](../../../contracts/k04-events.asyncapi.yaml), [`k04-errors.yaml`](../../../contracts/k04-errors.yaml); Cedar actions `registry.read`, `registry.manage`, `registry.admit` and entity `RegistryEntry` in [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema); action type `skill.publish` in [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml); evidence types `k04.entry` and `k04.admission` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  API[Registry API] --> DB[(Entries, versions,<br/>admissions, skills<br/>PostgreSQL)]
  API --> K03[K03: registry.manage / admit]
  CHK[Admission check<br/>in-memory index] --> DB
  K02[K02] --> CHK
  K03b[K03 step 5] --> CHK
  K10[K10] --> CHK
  K11[K11] --> CHK
  K11 -- skill.publish --> SK[Skill intake]
  SK --> DB
  EV[Event consumer] -- K12 withdrawn, K21 revalidate, K08 result --> DB
  DB --> PUB[Events + K13 evidence]
```

| Block | Task |
|---|---|
| Registry API | Entries, versions, reviews, admissions; every write checked by K03 and evidenced |
| Admission check | Index of active admissions per (subject, version, area), rebuilt from events; p99 ≤ 5 ms (7) |
| Skill intake | Receives `skill.publish` from K11 (class A: verifies the action token itself with the K20 library guardian), validates the skill, stores it as a new version in state `proposed` or, if the scope is `personal`, `admitted` |
| Event consumer | K12 `entry.withdrawn` → withdraw skills; K21 consequence `revalidate` → state `revalidation`; K08 `revalidation.passed` → await confirmation |

---

## 2. Data model

| Entity | Fields |
|---|---|
| `entry` | id, kind (`agent`, `tool`, `skill`, `knowledge_space`, `model`, `app`, `workflow`), subject (2.3), name, area (or `installation` for models), owner (person), responsible (person), purpose (catalogue id), risk class (`minimal`, `limited`, `high`), cost reference (K16), state (`active`, `retired`), created |
| `version` | entry, semver, manifest (per kind, JSON), manifest hash, change note, created, created by, origin (`human`, `generated`, `marketplace`, or `external` for an agent that runs outside the platform, such as a person's AI client), test run (K08) |
| `admission` | id, version, area, state (`proposed`, `admitted`, `suspended`, `revalidation`, `expired`, `revoked`, `rejected`, `superseded`), limits, valid until, requested by, requested, reviewer, decided, inherited from, incident, reason and evidence of the last change |
| `revalidation` | admission, incident, and what K08 has reported last: run, result, time (3.2) |
| `limits` | action types[], tools[], models[], data classes[], autonomy ceiling, max runtime, max steps and max sessions (K06 LLD 2.1), contacts[] (agents or agent kinds it may send requests to), rule of two profile (which of untrusted input, sensitive data, external effect the agent may combine; at most two, I-07) |
| `skill_meta` | version, scope (`personal`, `team`, `area`), expires, sources[], helpful, harmful |

Admission only restricts: K03 intersects `limits` with the person's rights and the delegation (I-16).

### 2.1 Manifests per kind

The contract [`k04.manifest.v1`](../../../contracts/k04-manifest.schema.yaml) has a closed schema per kind. K04 checks a manifest when its version is registered and refuses members it does not know (`k04.invalid.manifest`); the components that run something check what they load with the same schema.

| Kind | Manifest |
|---|---|
| `agent` | description, instructions, the models it is tested with, data classes, tools, skills (by name, or every admitted one of a scope with `skill_slots`), knowledge spaces, action types, autonomy wanted, rule of two profile, limits of a session, extraction schemas (K06 LLD 4.1), kinds of triggers (stage 2); its test suite is in K08, and the version names the run; `personal: true` for an agent every person of the area may activate as their own instance (K01 LLD 2.7), admitted once for all instances; `organisational: true` for an agent bound to a K02 service account (ADR-0025), mutually exclusive with `personal`; `people_related: true` with `about_people` (3); `exposure: external` for a front agent (ADR-0027), which also publishes an agent card, enters the schema with stage 3 |
| `agent` with origin `external` | AI client of a person (K01 LLD 2.3): description, who makes it, its client at K02, the read-only MCP tools it may call, data classes. It has no instructions and no tests in the platform |
| `tool` | protocol (MCP, REST/OpenAPI, Microsoft Graph, SMTP), endpoint, tool class (A/B/C), guardian, the action types offered or its reading operations (`reads`) or both, and with action types `outcome` (guarantee `idempotent`, `verifiable` or `unverifiable`, with `idempotency_header`, or `correlation_field` and `log_max_lag_s`; shown by K08 tests; `unverifiable` admits autonomy up to `supervised`, ADR-0034, K11 LLD 2.4) |
| `skill` | `SKILL.md` text (front matter with exactly `name`, which is the subject, and `description`, each on one line; then instructions), scope, last day, tools the text mentions, sources. Its hash is that of the manifest |
| `knowledge_space` | description, highest data class, writers; the subject is the K09 space id |
| `model` | description, provider, version, location, data classes, model card link; the subject is the K10 catalogue id |
| `app` | standard app connected via K07: system, K09 connectors, action types (product types, or an action type package of the installation, ADR-0023, admitted with the app), inbound event types, workflow templates |
| `workflow` | K07 workflow definition (steps, approvals, triggers), see [K07 LLD](../K07-workflows-apps/lld.md); its name is the subject and its version that of the registry |

**What an agent reads about a tool** is what a person has admitted: the description of the tool, and for each reading operation its name, its description and the JSON Schema of its parameters with their descriptions. The agent gets exactly these texts, in tests (K08 LLD 4.5) and in operation, and never what the server of the tool says about itself at that moment. A server that changes the description of a tool could otherwise lead every agent that uses it astray, and nobody would notice. So:

- A reading operation changes nothing in the target. Whatever does is an action type and goes through a declaration to K11.
- Names are those of the tool itself, for an MCP server the names of its tools. Two reading operations of a tool never have the same name.
- The schema of the parameters is complete in itself. Every `$ref` begins with `#/`, and it has none of the names with which a schema points elsewhere (`$schema`, `$id`, `$anchor`, `$dynamicRef`, `$dynamicAnchor`, `$recursiveRef`, `$vocabulary`). Schemas of MCP servers often have `$schema`; whoever takes one over takes it out. It allows no parameters that it does not name.
- A model gets these texts with every question. So a tool has at most 50 reading operations, a schema at most 8 KiB and all operations together at most 64 KiB, as canonical JSON.

K04 refuses everything else with `k04.invalid.manifest`. What the schema of the contract cannot say, it checks itself and names the operation.

**In operation nobody can read with a tool yet.** No component has a way for it, and which crossing takes it is not decided (K11 LLD, L11-9). The manifest and the tests are the same in either case, so they come first. Until the way exists, the report of K08 names every tool with which an agent reads only in tests, so that nobody who admits the agent takes it for ready. What another version of a tool means for the agents that use it is still open; K08 LLD 6.2 has a proposal.

What the schema cannot say, K04 checks besides it: name, version and purpose of a workflow and name of a skill equal those of the entry and the version; data classes are in the catalogue of K03; an organisational agent has at least risk class `limited`, a people-related one `high`; the namespace of an action type package is no prefix of the product, and everything the package adds is inside it (K11 LLD 2.3). Whether another application has the namespace shows when somebody admits it: at most one application of the installation is in force with a namespace, a suspended one included (`k04.conflict.namespace_taken`). The contacts of an agent are not in its manifest, because they are entries of one installation: the request names them, the reviewer narrows them. A tool is admitted at most for the autonomy that its class, its guardian and its outcome guarantee allow (K11 LLD 2.1 and 2.4).

### 2.2 Version rules

- A **patch** version (text, description) inherits the admission of the previous version, evidenced. The previous version is the highest one below it with the same major and minor number. In every area where that version is admitted, the patch version takes over limits and end date, and the old admission is `superseded`. The new one names it (`inherited from`) and has no reviewer of its own. An admission that is suspended or in revalidation is not taken over.
- Text is the description, the instructions of an agent, the link to the model card and the version number inside a workflow. A tool has no such text: an agent reads what it says about itself (2.1), so every change of its manifest needs a new admission. Everything else counts as a right, also the order of a list, because K04 compares canonical JSON and does not judge what a change means.
- A patch version of an agent of the platform inherits only if K08 has tested it (3). When K08 does not answer, the version is not registered, because nobody knows whether it inherits. A version of a `team` or `area` skill never inherits, because its text is all there is to review (4).
- A **minor or major** version, or any change of tools, action types, models, data classes or autonomy, needs a new admission. A patch version with such a change is registered, but inherits nothing.
- The previous admission stays until the new one is decided; at most one admitted version per (entry, area). The new one then replaces it (`superseded`).
- A version never changes after its registration. Manifests are compared by their hash (SHA-256 over canonical JSON, RFC 8785).

### 2.3 Names of what is registered

Others ask about an entry by the name under which they use it, its **subject**:

| Kind | Subject |
|---|---|
| `agent` | ID of the entry; K02 keeps it as `admission_ref` of the agent definition |
| `model` | ID in the model catalogue of K10 |
| `tool` | ID of the tool in K11, without a version |
| `knowledge_space` | ID of the space in K09 |
| `app` | Name of the system |
| `workflow` | Name of the K07 definition |
| `skill` | Name of the skill |

A tool has an ID of the form that K11 and K20 use: 2 to 63 small letters, digits and hyphens, beginning with a letter or a digit. Under another one it could be admitted, but K11 could not call it. The ID must also not have the form of a UUID (`k04.invalid.request`). A halt names a tool by this ID (K14 LLD 2), and somebody in a hurry could take the ID of the entry for it, which would stop nothing. When no tool looks like that, such a halt can be refused as a mistake. The rule holds for what is registered from now on. An entry that is there keeps its subject and its admissions, and K04 does not report it: whoever has such a tool retires the entry and registers the tool under another ID.

A subject never changes, and there is one active entry per kind, area and subject. An entry belongs to an area and can be admitted only there. Only models can belong to `installation`, a reserved name that no area has; every area may ask for the admission of such an entry, and each admission holds for one area.

The purpose of an entry is one that K03 knows in this installation. An agent can only have a purpose that allows agents, because K03 would refuse it everything under another one (`k04.invalid.request`).

---

## 3. Admission flow

1. Owner registers a version (`registry.manage`). The responsible person and the registry administrators of the area may do the same, so that an entry stays manageable when its owner has left.
2. Owner requests admission for an area with limits. For agents, K08 must report the test suite passed for this version: K04 reads the run that the version names (`getTestRun`, with the token of whoever asks) and compares its manifest hash. Without a passed run of exactly this manifest there is no request (`k04.conflict.not_passed`), and without an answer of K08 neither. An agent of origin `external` runs outside the platform and has no suite.
   **Limits** only narrow: what is asked for lies within the manifest, what the reviewer sets within what was asked for (`k04.invalid.limits` otherwise). K04 stores every limit of the kind (table below). One that is not given is taken from the manifest; what the manifest does not name is not allowed, and `contacts` without an entry means nobody.
3. Reviewer decides (`registry.admit`). K03 baseline forbids the owner and any agent; risk class `high` needs an explicit area rule. **Four eyes** also means that K04 refuses whoever asked for the admission or registered the version (`k04.forbidden.self_admission`), because the owner need not be the one who does either. While an admission is proposed, owner, responsible person, purpose and risk class of the entry do not change; purpose and risk class not while one is in force either.
   **People-related agents** (manifest `people_related: true`, ADR-0026) get risk class `high`, need the K17 review (K17 LLD 4) and the mandatory K08 cases. Their manifest says in `about_people` what they do with data about others: `availability`, `absence`, `working_time` and `stated_wishes` are possible. K04 refuses any manifest of an agent or a tool that declares ranking, scoring or assessing people, allocation by skill, behaviour or performance, per-person history statistics, or emotion inference (`k04.invalid.purpose`); without such tools no agent can use one. These refusals are hard limits (H-01, H-05 of the K18 feature catalogue) and have no switch. Admitting a people-related agent at all additionally needs the switchable feature `people.availability-agents` to be on in the area (`k04.forbidden.feature_off` otherwise; ADR-0028); when it is switched off, admitted entries stay admitted but K06 starts no sessions.
4. Decision is evidenced (`k04.admission`) and published (`k04.admission.changed`); caches in K02, K03, K10, K11 invalidate.
5. Admissions expire (default 12 months; `high` 6 months; a request can only be shorter). The time counts from the day of the request, and days are those of UTC. K21 tracks the obligation 30 days before; the event carries the last day. After it the check answers `expired` at once; evidence and event follow within seconds, or as soon as K13 answers again.

K04 asks K03 about the entry with its kind, risk class, owner and responsible person, and with the **area in which the right is used**: that of the admission, otherwise that of the person's token. Entries of `installation` are therefore managed from any area, by the people of the entry and by the registry administrators there, and admitted in every area by its own reviewers.

**Which limits there are** depends on the kind; a limit that a kind does not have is refused.

| Kind | Limits |
|---|---|
| `agent` | All of them |
| `agent` of origin `external` | Tools and data classes. Its autonomy is always `assist`, because its person is in front of it |
| `tool` | Action types, and the autonomy up to which agents may use it |
| `model` | Data classes |
| `app` | Action types: those of the product that it uses and those of its package |
| `knowledge_space`, `workflow`, `skill` | None; their admission is all or nothing |

Duration, steps and parallel sessions that neither the manifest nor the admission names stay open, and the defaults of K06 hold (K06 LLD 2.1).

**Changing the state of an admission.** Whoever may manage the entry or admit it can suspend and revoke, because both only take away. A suspended admission comes back like a new one: by a second person with `registry.admit`, who then is its reviewer. What an incident blocks has rules of its own (3.2). A revoked, rejected, expired or superseded one never comes back. When an entry is retired, all its admissions are revoked.

### 3.1 Check

`GET /v1/check?kind=…&subject=…&version=…&area=…` returns `admitted`, the state, the limits, the hash of the manifest and a `max_age` of at most 60 s, less when the admission ends sooner. Callers may cache up to `max_age`; events invalidate earlier. Without a version the answer is about the admission in force. What is not registered, or never was proposed for the area, is answered with state `none`, not with an error: it is not admitted. There are limits in the answer only when something is admitted.

A model can be registered for the installation and by an area for itself, so two admissions of one subject can be in force in that area. If one of them is suspended or in revalidation, the model is not admitted; otherwise the entry of the area counts.

The answer also names the origin of the version. K21 asks before an agent has to pass its tests again, and once more when no block was reported: an agent that is not admitted does not run, and one of origin `external` has no tests, so K04 blocks neither of them (3.2).

Components ask on their own account with the purpose `system.admissions`, because the answer is the same whoever is behind the call. An instance that does not know the state of the platform (no current revocations of K02, no database) answers `halted` instead of guessing; the callers use what they have cached for at most 60 s and then halt (K03 LLD 9).

### 3.2 Revalidation (stage 2)

1. K21 publishes the consequence `revalidate` with the incident and the entry of the agent (K21 LLD 2.2). K04 sets the admission in force to `revalidation`: no new runtimes (K02), next step of running sessions refused (K03 step 5). Whoever may manage the entry or admit it can do the same by hand, but only with an incident.
2. K04 announces the state with the incident. K08 runs the suite plus the cases of the incident and reports (K08 LLD 6); K04 keeps the last result at the admission.
3. After a pass the responsible person of the entry confirms exactly this run, and the admission returns to `admitted`. Until then every attempt is refused (`k04.conflict.revalidation_open`). Every change of the admission is evidenced and names the incident.

- Only agents of the platform are tested again, because K08 tests nothing else. K04 leaves an agent of origin `external` as it is, and one that is not admitted, for it does not run. K21 learns both from the check (3.1): the revalidation has failed then, and the incident says why, but that is no incident of its own. When an admitted agent of the platform is not blocked within 5 minutes, K21 makes an incident of that, because the agent may still run (K21 LLD 2.2).
- One incident leads to one revalidation of an admission, so an event that comes twice changes nothing. When another incident comes in the meantime, it starts anew: what K08 has found for the first one does not count any more.
- Nothing gets around the tests. What is in revalidation cannot be suspended, its version cannot be admitted by another request, and no patch version takes it over. It can be revoked, and another version, which K08 has tested itself, can take its place.
- A suspended admission stays suspended: it is blocked already, and only a second person gives it back.

### 3.3 Agent directory (stage 2, ADR-0022)

The internal address book of agents: which agents exist, for whom they act, what they answer, and which of them the caller may ask.

- **Entries** are listed agent deployments: the admitted agent (K04 entry and version), the person it acts for (K02 deployment `person`; for a personal assistant one entry per personal instance), a handle (K02 deployment `handle`), purpose, a short description and `accepts` (kinds of request it answers, e.g. scheduling). A personal agent is listed only when its person turns listing on in K01; area agents (e.g. an HR assistant) are listed by their responsible person. **Organisational agents** (agent manifest `organisational: true`, bound to a K02 service account, ADR-0025) are shown only to people on the account's user list and to agents whose person is on it.
- **Who may ask whom** is the intersection of three things: the caller's admission limit `contacts` (set by the reviewer), the K03 decision `agent.request` for the caller's person (default: listed, active agents of the installation; area rules may narrow it), and the receiver's inbound order or its person (K02 LLD part 2, 6.5).
- `GET /v1/directory` returns only entries the caller may ask, filtered by those rules. Being listed is no promise to answer.
- **External agents** (ADR-0027, stage 3): each area keeps an allow-list of external agents (agent card URL, domain, signing key, highest data class to disclose; `/v1/areas/{area}/external-agents`, four eyes) that its agents may ask; the reviewer sets `contacts` to entries of that list. Front agents with `exposure: external` are not in the internal directory; their cards are published by K01.
- **Across areas** (ADR-0024): the directory covers listed agents of all areas of the installation; asking an agent of another area is allowed by the baseline exception, unless that area's rules switch it off. The request gives no rights in the other area.
- The directory is rebuilt from K04 admissions and K02 deployment events; a suspended agent or a revoked admission disappears within 10 s.

### 3.4 Reading

A person reads entries, versions and admissions of the area of their token, and those of `installation`, as far as K03 allows `registry.read`: the owner, the responsible person, the registry administrators and the auditors of the area. An entry they may not read is answered like one that does not exist. Everybody else finds agents in the directory (3.3).

Components that run what is registered read entries and manifests on their own account (purpose `system.admissions`); the contract names them per operation.

---

## 4. Skills

- Published by the K12 publisher (stage 3, K12 LLD 3.4) as action `skill.publish` through K11: K03, rulebook (skill text is content), token, evidence.
- `personal` skills are admitted for their owner immediately; `team` and `area` skills need review like any version.
- **Area skills** (e.g. the company's writing rules or the new AI policy) are admitted **once** for all admitted agents of the area that declare the skill slot `area`; agents load the admitted version at session start. Because a skill is text only and never widens limits, this does not re-admit the agents; K08 runs a suite refresh in shadow (K08 LLD 6.1) and K04 withdraws the skill version if the refresh shows regressions.
- A skill is text only. Tools it mentions must be admitted for the agent separately; a skill never widens limits.
- K12 `entry.withdrawn` → all skill versions from that entry are `revoked`; agents load the previous admitted version or none.

---

## 5. Marketplace (stage 4)

Exports a version as a package: manifest, skill text, K08 test suite, signed with the installation's K18 key `k04.package`. Import validates the signature against a trusted publisher list and the schema, creates an entry with `origin=marketplace` and starts the normal admission. No data, admissions, sources or evidence travel.

---

## 6. Errors

| Code | Meaning |
|---|---|
| `k04.invalid.kind_not_enabled` | Kind not available in this build stage |
| `k04.invalid.manifest` | Manifest fails the kind's schema, or does not fit its entry or the catalogues |
| `k04.invalid.purpose` | Manifest declares a purpose outside the boundary of ADR-0026 |
| `k04.invalid.limits` | Limits or end date are wider than allowed |
| `k04.conflict.subject_taken` | Another active entry of the kind and area has this subject |
| `k04.conflict.namespace_taken` | Another application that is in force has the namespace of this package |
| `k04.conflict.version_exists` | Version already registered |
| `k04.conflict.not_passed` | K08 has not passed exactly this version of an agent |
| `k04.conflict.state` | Entry retired, admission already decided or ended, or already proposed |
| `k04.conflict.revalidation_open` | Admission cannot be restored before K08 passes |
| `k04.forbidden.self_admission` | Owner, author of the version or requester tried to decide (the owner also in the K03 baseline) |
| `k04.forbidden.feature_off` | People-related agent while `people.availability-agents` is off in the area |

[`k04-errors.yaml`](../../../contracts/k04-errors.yaml) has the reactions; the reasons of every component are in [`error-reasons.yaml`](../../../contracts/error-reasons.yaml).

---

## 7. Operations and tests

Two instances, PostgreSQL (CloudNativePG). Each of them ends admissions whose last day is over; one of them ends each admission. Tests: work of an admission check, cache invalidation in K03 ≤ 10 s, four-eyes (K03 test cases), version rules, revalidation end to end with K21 and K08, skill withdrawal, stage 1 kind restriction.

**The 5 ms of a check (1).** A test of the work has replaced a test of the time. A machine that is busy with something else changes the time, but not the work, so the tests of the unit count that:

- In a registry with 20,000 admitted models, PostgreSQL itself counts what 100 checks do. They read no table from its beginning and use no other tables than those of entries, versions and admissions. On average a check may use an index five times and read five rows in each of the three, and look at 30 pages of the database in all, while each table has 20,000 rows on hundreds of pages. It needs one row of each; the rest is room for what PostgreSQL looks up when it makes a plan.
- A check asks the database one question and no other component.

So a check does not become slower because the registry grows.

Nothing that was proven is lost. The test of the time took the best of five rounds on a CI runner, with the race detector. Green, it said that this runner had been fast enough once, not that an installation is; red, it could not tell a slow check from a busy runner. What it was there for, that a check stays fast in a full registry, is now tested on every machine alike, and more strictly: a lost index is found also where a fast machine would hide it.

The new test does not see a check that does the same work more slowly. The time itself is measured on the whole platform, without the race detector: `stand check speed` asks K04 whether a workflow is admitted ([tools/stand](../../../tools/stand/README.md#speed)). It compares the time with the 5 ms, but a run that misses them does not fail yet, and the registry of the stand is small (9).

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L04-1 | Trusted publishers for the marketplace | Stage 4: INIDIN as first publisher; customers add their own |
| L04-2 | Mapping of risk class to EU AI Act categories | Risk class `high` when the agent's purpose falls under Annex III; K17 reviews the mapping |
| L04-3 | No agent reaches K04 itself: the token of a step is made out to a crossing, K01 or K05 (K02 LLD part 2, 4). `listDirectory` and `getSkill` speak of agents that call, and nothing says which people may read a skill | K01 asks the directory for the person whose agent it is, and names the agent. K06 loads skills on its own account, with the check and `getVersion`; people read them as in 3.4 |

---

## 9. Deviations of the code from this design

| Design | Code | Reason |
|---|---|---|
| A change is effective and evidenced (3, step 4) | The entry is in the chain before the transaction ends. When the database fails in between, the chain names a change that did not take place; the caller got an error | K13 learns who decided only from the forwarded token, which K04 does not keep. The other order would let a change take effect without its proof (I-03) |
| The check reads an index in memory that is rebuilt from events (1) | It reads the database, with an index for the question | An index in memory follows a change by the way of its event, so a revoked admission would count a little longer in one instance than in the other. A check reads a few rows, also with 20,000 admissions (7) |
| 99 of 100 checks have their answer within 5 ms (1) | The tests of the unit count the work of a check. Its time is measured in an acceptance run, and missing the 5 ms does not fail it (7) | On a CI runner the time says as much about the runner as about K04: a unit test that measured it failed when its runner was busy. The reference hardware is not chosen (ADR-0032, E0-9) |
| Owner and responsible person are people (2) | K04 checks the form of the pseudonym, not whether the person is still active | K02 has no operation that tells K04 |
| Directory of agents (3.3) | Not built: `listDirectory` answers `k04.unavailable.not_built` | K02 has no agents and deployments yet. Nothing in its contract tells K04 which deployments there are, for whom, under which handle, and which of them are listed |
| Allow-list of external agents (3.3) | Not built: `listExternalAgents` and `addExternalAgent` answer the same | Outward-facing agents come in stage 3 |
| Skills (4) | People register and admit them like every other kind. Nothing takes over or withdraws what K12 has learned, and `getSkill` is not built | The publisher of K12 comes in stage 3 and needs K11, K19 and the K20 library guardian. Who may read a skill is open (L04-3) |
| People-related agents (3, step 3) | They can be registered, but a request for their admission answers `k04.unavailable.not_built` | K17 has no operation yet that says whether its review is done. Without the review the feature switch alone must not let them in |
