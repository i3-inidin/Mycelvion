# Mycelvion project brief

| | |
|---|---|
| **Project** | Mycelvion: enterprise knowledge and agent platform |
| **Version** | 16 Dec 2026, draft 0.4 (stage 0, ADR-0032; earlier: decisions E-01 to E-13 and ADR-0014 to ADR-0017 incorporated) |
| **Phase** | Planning. There is no code yet. |
| **Owner** | INIDIN OÜ (Estonia) |
| **Responsible** | Yves (i3-inidin) |
| **Licence** | AGPL-3.0 |
| **Authoritative sources** | [R1] Architecture diagram "One door for requests, three guarded crossings to the outside world, one proof for everything" (A4, 14 Dec 2026)<br>[R2] Report "Knowledge acquisition and the learning system" (14 Dec 2026, with addendum on the customer email) |

In addition, the architecture decisions in [decisions/](decisions/) apply. All other earlier work (previous plans, blueprints, feature catalogues) is historical. Where it contradicts [R1] or [R2], [R1] and [R2] prevail.

## 1. What it is about

Mycelvion is a platform through which people and AI agents in an organisation reach the same approved knowledge, the same tools and the same rules. It connects the organisation's existing systems like a mycelium instead of replacing them. It bases answers on evidence, releases actions under control, and learns from its own use.

Guiding principle from [R1]: **One door for requests, three guarded crossings to the outside world, one proof for everything.**

## 2. The problem

- Knowledge is scattered across file shares, wikis, mail, tickets, CRM and ERP, each with its own access rights.
- AI assistants and agents appear as isolated solutions. Nobody knows which agent may do what, on whose behalf it acts and what evidence it relies on.
- People and agents cannot tell contradictory, outdated and unreviewed content apart.
- Experience from daily work, such as which approach works or what a customer expects, gets lost.
- Recording and learning touch data protection, the AI Act and, at the customer, employee co-determination.

## 3. Goal and guiding principles

**Goal:** A governed foundation on which organisations run knowledge, assistants, agents and later a marketplace safely, with a visible state for every statement and complete proof of every action.

**Guiding principles** (from [R1] and [R2]):

1. **Governed plurality instead of uniform content.** "Consensus" is the visible state of each statement: source, owners, validity, second review, and the relations "supports", "contradicts" and "replaces".
2. **One door, one identity, one policy.** People and agents use the same access and carry a verified identity. Decisions are made in one place and enforced at the crossings.
3. **Three guarded crossings to the outside world:** knowledge, models and actions. Reading happens only through the knowledge layer, writing only through the action gateway.
4. **No proof, no crossing.** If the evidence chain fails, the platform halts.
5. **Connect, don't rebuild.** Standard apps and source systems stay where they are. The source's access rights continue to apply.
6. **Models are replaceable.** Learning happens in the platform's memory, not in model weights.
7. **The further an entry reaches, the more evidence it needs.** This applies to everything learned.
8. **Never learn about people.** Learning is about tasks, sources and procedures.

## 4. Audiences

| Group | What the platform gives them |
|---|---|
| Employees | An assistant that answers only from approved evidence, names source and status, and adapts to their way of working |
| Business units and knowledge owners | Visible contradictions and gaps, review and approval, drafts from completed work |
| Agent developers | Agent builder, registry, tools via MCP and API, a runtime with clear limits |
| IT, security, audit | One identity and policy for everything, kill switch, evidence chain, audit package |
| Works council and data protection | Their own review role, AI fact sheet, pilot mode, access and erasure with proof |
| External agents and vendors (later) | Access via MCP, A2A and REST; offers in the marketplace |

## 5. Scope

**In scope** (overall vision according to [R1] and [R2]):

- Access for people (web, Teams, later Slack) and for agents (MCP server, A2A, REST)
- Outward-facing agents from stage 3: website chat, ticket intake, order and contract status for consumers and business customers, an agent endpoint for external agents, voice through a provider in stage 4; no customer accounts or logins (ADR-0027)
- Identity: people from an external IDM via open standards; separate agent identity; agents act only with delegated user rights; short-lived action tokens from a token service
- Registry and marketplace for agents, tools, skills, knowledge spaces, models and apps
- Assistant, agent runtime, workflows connected to standard apps, agent builder
- Knowledge layer with connectors, source store, derivatives, retrieval with rights checks, and statements with status
- Provider-open model gateway with routing by task, cost and data class, and budgets per group; action gateway with a rulebook for agent behaviour, guardians in front of target systems, and a reporting system
- Learning loop with three memory levels (organisation, team, user) and four statuses (proposal, proven, reviewed, authoritative)
- Proof and control: evidence chain, kill switch, observability, costs, co-determination and data protection, keys and operations

**Out of scope:**

- Rebuilding standard apps such as ERP, CRM, mail or ticketing
- Training or fine-tuning model weights from use (at least in the first version)
- A single unified data model into which all knowledge is converted
- Assessing people or their performance

## 6. Build stages

Each stage requires the previous one ([R1]). Stage 0 tests the trust kernel before stage 1; from stage 0 on, every stage is built as complete paths through the platform, not component by component (ADR-0032). The learning loop is distributed across these stages according to [R2]. Unlike [R1], the model gateway and a minimal registry already come in stage 1 (ADR-0013); the internal catalogue comes in stage 3 and the marketplace across customers in stage 4.

| Stage | Platform ([R1]) | Learning ([R2]) |
|---|---|---|
| 0 | Trust kernel (ADR-0032): certificate authority (K22), keys (K18), evidence chain (K13), kill switch (K14), identity (K02) and access decision (K03) as one vertical path with one IDM; exit criteria E0-1 to E0-9 (post-quantum interoperability, workload enrolment, bootstrap, dependency matrix, failure behaviour, revocation, evidence recovery, key custody, baseline measurements); not released to customers | None |
| 1 | Identity (IDM, agent delegation, task plans), certificate authority (K22), minimal registry (agents and models), knowledge layer with connectors per open standard including Microsoft Graph (ADR-0015), assistant, model gateway with routing, web, Teams and MCP | Record every run in a structured way, capture feedback, evaluate unanswered questions and usage per source; personal, viewable memory |
| 2 | Full registry (tools, skills, knowledge spaces, apps), action gateway with token service, guardians and reporting system, first agents, Slack, special connectors for legacy systems | Drafts for owners: the system proposes, a person publishes |
| 3 | Internal catalogue | Autonomous learning within narrow limits: low-risk lessons per agent or team, with tests and expiry |
| 4 | Marketplace across customers | Organisation-wide sharing with impact measurement and recall |

## 7. Constraints

The legal frame of reference is that of the manufacturer, i.e. **Estonian law and EU law** (GDPR, AI Act, NIS2, Cyber Resilience Act, Data Act). Customers' national law, such as the German Works Constitution Act (BetrVG), concerns the deployment at the respective customer. The platform must support it (review role, pilot mode, aggregated metrics), but it is not the project's legal frame.

- One installable package per customer, three deployment sites: in the customer's Azure tenant, in the customer's data centre, operated by us in an EU cloud (ADR-0002)
- Provider-open models; the data class decides which providers a call may reach (ADR-0007)
- Keys per installation, held by the customer on request ([R1])
- AGPL-3.0 licence permanently, without a dual licence; source code of our own instances is also provided to customers (ADR-0011)
- Code from our own AGPL projects Custos, Actarius, Mnemosarch, Keyportis and Sigillarch may be adopted with attribution (ADR-0016)
- Co-determination at the customer: in Germany, for example, under section 87(1) no. 6 BetrVG as soon as usage is recorded ([R2]); comparable participation rights in other EU states are to be checked per target market
- AI Act, Annex III no. 4: systems that monitor and evaluate employees are high-risk; the obligations apply from 2 Dec 2027 ([R2]). The platform must be built so that it does not fall into this class.
- GDPR: purpose limitation, access, rectification and erasure, down to derived lessons ([R2])

## 8. Main risks

| Risk | Countermeasure in the design |
|---|---|
| Wrong knowledge becomes persistent through learning | Four statuses, independent confirmation, expiry, demotion on failure ([R2]) |
| Memory poisoning, leakage through tools | Never learn from content read; the action gateway limits what goes into tool calls ([R2]) |
| Acting agents cause harm | At most two of three: untrusted input, sensitive data, external effect; approval before action; kill switch ([R1]) |
| Review effort overloads experts | Review tiered by risk; "proven" is enough at low risk ([R2]) |
| Rollout fails on co-determination and data protection | Review role for the works council, pilot mode, metrics only aggregated ([R1], [R2]) |
| Scope too large | Strict build stages; stage 1 is a governed foundation, not a small all-rounder |

## 9. Success criteria

Starting values for the pilot are set in ADR-0009, among others:

- Share of answers with evidence and status
- Abstention rate when evidence is missing or contradictory
- No action without proof and approval
- Effect of each lesson in a before-and-after comparison
- Number of corrections per task type, never per person

## 10. Approach

1. **Done:** project brief, high-level design, README, decisions E-01 to E-13, review of the reference projects (P-01 to P-05)
2. **Now:** a separate high-level and low-level design for each component, plus all interfaces in detail
3. **Only then:** code, starting with stage 1

Everything is planned completely before code is written, so there are no surprises along the way.

## 11. Documents

- [High-level design](01-high-level-design.md)
- [Architecture decisions](decisions/)
- [Interface catalogue](02-interface-catalog.md)
- [Glossary](glossary.md)
- [README](../README.md)
