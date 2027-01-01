# Mycelvion

**A knowledge and agent platform for organisations: one door for requests, three guarded crossings to the outside world, one proof for everything.**

> Status: **Planning phase.** There is no code yet. The platform is first described completely, down to the detailed design of every component and every connection. Code comes after that.

## What it is about

In organisations, knowledge is scattered across file shares, wikis, mail, tickets, CRM and ERP. AI assistants and agents appear side by side, without shared rules for what they may do, on whose behalf they act and what they rely on.

Mycelvion connects these systems like a mycelium instead of replacing them. People and AI agents use the same door to reach the same approved knowledge, the same tools and the same rules:

- **Answers with evidence:** The assistant answers only from approved sources, names source and status, and abstains when evidence is missing or contradictory.
- **Visible state instead of a single truth:** Every statement carries its source, owners, validity and review state. Contradictions are shown, not averaged away.
- **Controlled actions:** Agents act only through a gateway that declares, decides, approves, executes and verifies. Where needed, a person decides.
- **One proof for everything:** Every decision, every retrieval and every action is recorded completely and can be verified independently.
- **Learning from use:** The platform learns from its runs which paths work and how individual users work. What it learns carries a visible status and is shared only after confirmation.

## Architecture at a glance

```
   People          AI agents         Triggers            Oversight and administration
       \               |               /                          |
        v              v              v                           v
  +-----------------------------------------------------+   +-------------------+
  | Access: one door for people and agents              |   | Proof and         |
  | Identity and policy: one identity, one policy       |-->| control           |
  | Registry and marketplace: only approved items run   |   |  Evidence chain   |
  | Work: assistant, agents, workflows, agent builder   |   |  Kill switch      |
  |        | every call carries identity,               |   |  Observability    |
  |        | principal and purpose                      |   |  Costs            |
  |   +----------+-----------+------------+             |   |  Co-determination,|
  |   |Crossing 1|Crossing 2 | Crossing 3 |  Learning   |   |  data protection  |
  |   |Knowledge | Models    | Actions    |  loop       |   |  Keys,            |
  +---+----------+-----------+------------+-------------+   |  operations       |
          ^            ^             |                       +-------------------+
     Source systems  Models     Target systems               Proofs and export
```

- **Reading** only through the knowledge layer, **writing** only through the action gateway, **models** only through the model gateway.
- **No proof, no crossing:** If the evidence chain fails, the platform halts.
- **Connect, don't rebuild:** ERP, CRM, mail and tickets stay where they are, with their own access rights.
- **One package per customer:** in the customer's own Azure tenant, in their own data centre, or operated by us in a European cloud.
- **Agents act only for a person or an accountable function:** through a person's delegation, or as an organisational agent under a service account that a named lead owns (ADR-0025); always with a short-lived token for each action.
- **Free choice of models:** any provider and local models, routed by task, cost and data class.

Details are in the [high-level design](docs/01-high-level-design.md).

## Build stages

| Stage | Platform | Learning |
|---|---|---|
| 0 | Trust kernel: certificates, keys, evidence chain, kill switch, identity, access decision as one tested path; not released to customers (ADR-0032) | None |
| 1 | Identity, knowledge layer, assistant, model gateway; web, Teams, MCP | Record every run, personal memory |
| 2 | Registry, action gateway, first agents | Drafts that a person publishes |
| 3 | Internal catalogue | Learning within narrow limits, with tests and expiry |
| 4 | Marketplace across customers | Organisation-wide sharing with impact measurement and recall |

## Documentation

| Document | Content |
|---|---|
| [Project brief](docs/00-project-brief.md) | Goal, scope, audiences, constraints, risks, approach |
| [High-level design](docs/01-high-level-design.md) | System context, components K01 to K22, paths through the platform, knowledge and memory model, dependencies, invariants, targets, operations |
| [Architecture decisions](docs/decisions/) | ADR-0001 to ADR-0040 |
| [Interface catalogue](docs/02-interface-catalog.md) | Rules for contracts, common types, list of all contracts ([`contracts/`](contracts/)) |
| [Components](docs/components/) | High- and low-level design per component; all components K01–K22 (stage 1 and stage 2) |
| [Installation guide](docs/operations/installation.md) | Prerequisites per site, steps and owners, readiness check |
| [Restore from a backup](docs/operations/restore.md) | Order of the steps, who does each, what the platform repeats by itself, what people do again, and what nobody can know |
| [Threat model: privileged administrators](docs/operations/threat-model-administrators.md) | What cluster, key store, database and platform administrators, INIDIN OÜ and the hosting provider can do; what is prevented, detected and left |
| [Roles under the GDPR and the EU AI Act](docs/operations/legal-roles.md) | Controller, processor, provider and deployer per party; duties and the product functions that support them |
| [Glossary](docs/glossary.md) | Terms used in the documents |

The component designs are written in the order given in section 9 of the high-level design.

## Contributing

Everyone who contributes, people and coding agents alike, follows the [coding guideline](docs/guidelines/README.md): small files, one structure, documentation in step with the code, and post-quantum safe cryptography. Coding agents start with [`AGENTS.md`](AGENTS.md).

## Licence

[GNU Affero General Public License v3.0](LICENSE), permanently and without a commercial dual licence. Anyone who modifies Mycelvion and offers it as a service provides the source code to their users, just as we do ourselves.

Maintained by INIDIN OÜ (Estonia).
