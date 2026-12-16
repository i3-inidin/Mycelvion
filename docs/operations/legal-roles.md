# Roles under the GDPR and the EU AI Act

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.1 |
| **Scope** | Who is controller, processor, provider and deployer for an installation of Mycelvion, and what the platform supplies to each role |
| **Origin** | External architecture review of 16 Dec 2026 (ADR-0028 covers the operator's decisions, not the roles of vendor and customer); continued by Yves on 16 Dec 2026 |
| **Legal frame** | EU law and Estonian law (INIDIN OÜ is established in Estonia) |

This document records the role model the design assumes. It is not legal advice. As in [ADR-0028](../decisions/ADR-0028.md), the operator decides on the use of the platform in its own jurisdictions; this document says which duties the design places on whom and which product functions support them. Statements marked **[to verify]** need confirmation by counsel before the first contract.

---

## 1. Parties

| Party | Who |
|---|---|
| Vendor | INIDIN OÜ: develops, builds, signs and ships Mycelvion; at deployment site C also runs installations technically |
| Operator | The organisation that runs an installation and decides on its use, normally the customer (glossary, ADR-0028) |
| Persons concerned | Employees and other users of the operator, its customers and contacts, people named in content |
| Model providers | Providers of the language and embedding models that K10 calls |
| Hosting provider | Azure at site A, the customer's data centre at site B, INIDIN OÜ's hosting at site C |

---

## 2. GDPR

| Role | Party | Basis |
|---|---|---|
| Controller (Art. 4(7)) | Operator, for all personal data processed in its installation | The operator decides purposes and means: sources, areas, agents, retention, feature switches |
| Processor (Art. 28) | INIDIN OÜ at site C; at sites A and B only during an approved support window (K18 LLD 6.5) | Data processing agreement with the operator for both cases |
| Sub-processors | Hosting provider at site C; model providers that INIDIN OÜ contracts for site C installations | Listed in the data processing agreement; changes announced in advance |
| Processor of the operator | Model providers the operator contracts itself (sites A and B) | The operator's own agreements |

- **Design rules that keep these roles true:** INIDIN OÜ has no permanent access to sites A and B (K18 LLD 6.5). The package and updates carry no personal data. Logs, metrics and traces are collected inside the installation and contain no content and no real names (K18 LLD 6.4); the design sends none of them to INIDIN OÜ.
- **Transfers outside the EEA** (Chapter V) happen only where K10 routes a data class to a model outside the EEA. The data class decides before routing (I-19); the operator sets which models a class may reach.
- **Duties the operator carries and the platform supports:** information duties (Art. 13, 14), access and erasure (Art. 15, 17) through K17, records of processing (Art. 30), data protection impact assessment (Art. 35) with the K17 template, security of processing (Art. 32) through the invariants and the [threat model](threat-model-administrators.md).
- **Estonian law** supplements the GDPR through the Personal Data Protection Act (*isikuandmete kaitse seadus*). The supervisory authority for INIDIN OÜ is the Estonian Data Protection Inspectorate (*Andmekaitse Inspektsioon*). An operator in another member state answers to its own authority.

---

## 3. EU AI Act

| Role | Party | When |
|---|---|---|
| Provider (Art. 3(3)) | INIDIN OÜ | For Mycelvion as an AI system placed on the market under its name. INIDIN OÜ does not provide a general-purpose AI model: models are used through K10, and their weights are not changed (I-14) |
| Deployer (Art. 3(4)) | Operator | For its use of Mycelvion and of the agents it admits |
| Provider of a high-risk system (Art. 25(1)) | Operator **[to verify]** | When the operator admits an agent whose purpose falls under Annex III, it changes the intended purpose of the platform and becomes provider of that agent. INIDIN OÜ then cooperates as Art. 25(2) requires (information, technical access) |
| Provider of the model | Model provider | Duties for general-purpose AI models (Art. 53, 55) stay with them |

- **Intended purpose.** Mycelvion is built so that it does not fall under Annex III (project brief, section 7). The product boundary of ADR-0026 excludes ranking, scoring or assessing people and per-person statistics, and these are hard limits (ADR-0028 point 8). The intended purpose stated in the customer documentation must match this boundary.
- **Agents with risk class `high`.** K04 gives risk class `high` to people-related agents and to agents whose purpose falls under Annex III (K04 LLD, L04-2). Their admission needs the K17 review. The admission dialogue tells the operator that it may become provider of such an agent under Art. 25 **[to verify]**.
- **Transparency (Art. 50).** The AI notice on every answer to a person (Art. 50(1)) is a provider duty and a hard limit (ADR-0027 point 9, ADR-0028). Marking of generated content (Art. 50(2)) is a provider duty for content that leaves the platform; the design does not yet say how outgoing actions mark generated text (R-03). Disclosure of generated text published to inform the public (Art. 50(4)) is a deployer duty.
- **AI literacy (Art. 4).** Provider and deployer each take measures for the people who operate the system for them.
- **Logs.** Deployers of high-risk systems keep logs for at least six months (Art. 26(6)); providers design for automatic logging (Art. 12). K13 keeps evidence entries for three years by default (K13 LLD 2.3), which covers both.
- **Application dates.** Art. 50 applies from 2 August 2026. After the Digital Omnibus on AI (2026), obligations for stand-alone high-risk systems apply from 2 December 2027 and for high-risk systems in products from 2 August 2028 **[to verify against the Official Journal]**.

---

## 4. What the platform supplies per role

| Duty | Role | Product function |
|---|---|---|
| Records of what the system did | Provider, deployer, controller | K13 evidence chain, audit package and verifier (K13 LLD 5) |
| Access and erasure requests | Controller | K17 (K17 LLD 3) |
| DPIA, works council review | Controller, deployer | K17 template and review role (K17 LLD 4) |
| Human oversight | Deployer | Approvals in K01 and K11; a person decides (ADR-0026, ADR-0028 point 8) |
| Turning off features restricted in a jurisdiction | Deployer, controller | Feature switches (ADR-0028, K18 LLD part 2) |
| AI notice | Provider | K01, hard limit |
| Risk class per agent, review before admission | Deployer, provider under Art. 25 | K04 admission, K08 test suites, K17 review |

---

## 5. Open points

| No. | Point | Proposal |
|---|---|---|
| R-01 | Data processing agreement for site C and for support windows at sites A and B | Template with the sub-processor list; counsel to draft |
| R-02 | Art. 25 for operator-admitted agents with risk class `high` | Counsel to confirm; then a notice in the K04 admission dialogue and the customer documentation |
| R-03 | Art. 50(2) marking of generated content | Decide which outgoing actions carry generated text and how K11 marks them |
| R-04 | Cyber Resilience Act | INIDIN OÜ as manufacturer of a product with digital elements: vulnerability and incident reporting, support period, SBOM (K18 already builds one). Check dates and scope with counsel |
| R-05 | NIS2 for operators | Operators in NIS2 sectors need incident reporting; K21 and K13 supply the records. Customer documentation to say so |
