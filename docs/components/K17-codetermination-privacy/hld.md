# K17 Co-determination and data protection: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.2 (holder registry, legal holds and the way data is handed over, section 4) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K17, I-09, I-12, I-13; [K13 LLD](../K13-evidence-chain/lld.md) 2.3 and 5.2, [K18 LLD](../K18-keys-package-operations/lld.md) (destruction certificates), [K03 catalogues](../../../contracts/k03-catalogues.yaml) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K17 gives employee representatives, data protection officers and data subjects what they need to trust the platform: a review role, an AI fact sheet, a pilot mode, and access and erasure requests that are carried out across all components **with proof**.

## 2. Responsibility

- **Review role** for employee representatives (customer side, e.g. a works council under national co-determination law): read-only insight into configuration, policies, purposes, data classes, retention, dashboards with aggregated figures, and the fact sheet; never individual data.
- **AI fact sheet** per installation: models and providers in use, data flows, purposes, retention, human oversight, limits, generated from the live configuration.
- **Pilot mode:** restricted groups, banner, extra logging of aggregated quality, end date.
- **Data requests** of people (GDPR Art. 15–22): access, erasure, rectification, objection; orchestration across components and a proof package.
- **Legal holds:** keep the data of people that a legal claim needs; two people set and release them, and every component asks before it deletes.
- **Records of processing** (GDPR Art. 30) and inputs for the data protection impact assessment (Art. 35), generated from catalogues and configuration.
- Access to personal parts of the evidence chain only through approved cases (K13 audit packages with `include_personal_parts`).

## 3. Boundaries

- K17 does not hold the data; each component erases its own and confirms.
- K17 does not judge legal questions; it supplies facts and proof. The customer remains controller; INIDIN OÜ (Estonia) acts as processor where it operates installations (site C).
- Co-determination agreements are the customer's; K17 provides the review role and configuration switches they need.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Requests with the confirmations of the holders, proof packages, legal holds, fact sheet, review views, pilot mode | `k17.privacy.v1` (OpenAPI) |
| Provided | Events: request opened (holders act on it), resumed, delayed, completed, rejected; review of a legal hold due, and its outcome | `k17.events.v1` (AsyncAPI) |
| Provided | Registry of the holders of personal data: K01, K02, K05, K09, K12, K13 and K16 in stage 1; and of the components that have such data and are not asked, with the reason | `k17.holders.v1` (YAML catalogue) |
| Used | Data of an access request, page by page, from the holder that the registry names | contract of the holder, e.g. `k16.budget.v1` |
| Used | Destruction of the keys of a person | `k18.key-service.v1` |
| Used | Erasure of objects that the controller has decided about, and before it whose data that takes | `k09.retrieval.v1` |
| Used | Whether a person is known, and their areas | `k02.identity.v1` |
| Used | Configuration facts | K03 catalogues and policies, K10 catalogue, K16 budgets |
| Used | Evidence | `k13.evidence.v1` |
| Used | Checkpoint that proves K17's entries in a proof package | `k13.checkpoints.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K17-D1 | **Event-driven orchestration with confirmations:** K17 publishes a request; every component holding personal data confirms with evidence | No component is forgotten; proof is complete |
| K17-D2 | **Erasure by key destruction** where data must stay verifiable (K13 person keys, K12 user rings, K09 object keys) | Verifiability and erasure together (K13 2.3) |
| K17-D3 | **Fact sheet generated from configuration**, not written by hand | Always current |
| K17-D4 | **Review role as a K03 role** with fixed read-only permissions and no access to individual data | Enforced like any other right |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Incomplete erasure | Registry of the holders, in which every component has to be that keeps personal data; request stays open until all confirm; deadline alert |
| Review role sees individual data | Baseline policy forbids it; views aggregated with minimum group size |
| Backups keep erased data | Destruction certificate states `backup_free_from` (K18); after a restore a holder erases again what it has confirmed, unless the controller has refused the request, and learns from K17 only its own erasures (LLD 3.6) |
