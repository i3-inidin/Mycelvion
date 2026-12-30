# K04 Registry and marketplace: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.2 (four eyes for authors and requesters, D4) |
| **Build stage** | 1 (minimal: agents and models), 2 (tools, skills, knowledge spaces, apps), 3 (internal catalogue), 4 (marketplace across customers) |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K04, I-15, I-16, data model "Registry entry"; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0007](../../decisions/ADR-0007.md), [ADR-0014](../../decisions/ADR-0014.md); [K02 LLD](../K02-identity/lld.md), [K03 LLD](../K03-access-decision/lld.md), [K12 LLD](../K12-learning-loop/lld.md), [K21 LLD](../K21-reporting-system/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K04 is the one catalogue of everything that may run: agents, tools, skills, knowledge spaces, models, apps and workflows. Each entry has an owner, a purpose, a risk class and costs. **Only registered and admitted items run.** Admission only ever restricts; it never grants a right a person does not have (I-16).

## 2. Responsibility

- Register entries and their versions, with owner, purpose, risk class, costs and a manifest per kind.
- **Admission:** review and admit a version for an area, with limits (action types, tools, models, data classes, autonomy ceiling, validity). Four-eyes: the owner never admits their own entry.
- Answer the admission check for K02 (new runtimes), K03 (step 5), K10 (models) and K11 (tools), fast and cacheable.
- Keep learned procedures as **versioned skills** (from K12, via a K11 action), with scope, owner, expiry and sources; withdraw them when K12 withdraws the entry.
- Suspend or put entries into **revalidation** on request of K21 and K08; restore only when K08 reports a pass and the responsible person confirms.
- Stage 4: a marketplace across customers for signed templates and skills, never data (I-15).

## 3. Boundaries

- K04 does not decide rights (K03), does not hold identities (K02 holds agent definitions and refers to the K04 admission), does not execute anything (K06, K11) and does not test agents (K08).
- K04 holds no customer content beyond skill text and manifests; knowledge spaces are only referenced (contents live in K09).

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Entries, versions, admissions, admission check, skills | `k04.registry.v1` (OpenAPI) |
| Provided | Events: entry changed, admission changed, skill published or withdrawn | `k04.events.v1` (AsyncAPI) |
| Consumed | Skill publication | `skill.publish` action from K11 (`k11.action-types.v1`) |
| Consumed | Revalidation requests, results | `k21.report.v1`, `k08.builder.v1` |
| Consumed | Entry withdrawn | `k12.events.v1` |
| Used | Owners, agent definitions | `k02.identity.v1` |
| Used | Who may manage and admit | `k03.decision.v1` (`registry.read`, `registry.manage`, `registry.admit`) |
| Used | Evidence | `k13.evidence.v1` |
| Used | Signing of marketplace packages (stage 4) | `k18.key-service.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K04-D1 | **Own Go service**, PostgreSQL, in the core package from stage 1 | Every crossing depends on the admission check |
| K04-D2 | **Admission per version and area**, never per entry: a new version needs a new admission (minor changes may inherit, see LLD) | Changes to an agent or tool change its risk |
| K04-D3 | **Admission only restricts** (I-16): its limits are intersected with the user's rights and the delegation in K03 | ADR-0004 |
| K04-D4 | **Four-eyes** in K03 baseline: the owner never admits their own entry; K04 also refuses the author of the version and whoever asked for the admission; risk class `high` needs an explicit area rule (e.g. data protection officer) | ADR-0014 |
| K04-D5 | **Skills in the open Agent Skills format** (`SKILL.md` with front matter), stored as text with hash, never as executable code | Portable, readable, reviewable |
| K04-D6 | **Revalidation is a state**, not a flag: no new runtimes, running sessions end at the next step | HLD K21 |
| K04-D7 | Marketplace (stage 4) exchanges **signed packages** of templates and skills only; never data, never admissions | I-15; each customer admits on their own |

## 6. Stage 1 scope

Stage 1 ships the minimal registry: entries of kind `agent` and `model`, admissions, the admission check, events and evidence. Tools, skills, knowledge spaces, apps, revalidation via K08 and the marketplace follow in stages 2 to 4. The API is the same; stage 1 rejects the other kinds with `k04.invalid.kind_not_enabled`.

## 7. Risks

| Risk | Countermeasure |
|---|---|
| Registry outage stops all agents | Check results cached ≤ 60 s in K02, K03, K10, K11; then halt for agents and models, people continue (K03 LLD) |
| Rubber-stamp admissions | Four-eyes, manifest diff shown on review, admissions expire (default 12 months) |
| Learned skills spread wrong procedures | Skills carry sources, scope and expiry; withdrawn everywhere when K12 withdraws the entry; skill text is content checked by the K11 rulebook |
| Marketplace as a data channel between customers | Packages are signed, schema-checked and contain no customer data; import is an admission like any other |
