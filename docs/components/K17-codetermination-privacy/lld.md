# K17 Co-determination and data protection: low-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.8 (holders call on their own account 3; credential bindings in the front holder row, ADR-0031; call recordings with consent, ADR-0029; front holder row; review of people-related agents; attestation records 6; holder registry for stage 2, legal hold 3.1) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k17-privacy.openapi.yaml`](../../../contracts/k17-privacy.openapi.yaml), [`k17-events.asyncapi.yaml`](../../../contracts/k17-events.asyncapi.yaml); evidence types `k17.*` in [`k13-event-types.operations.yaml`](../../../contracts/k13-event-types.operations.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Request service | Data subject requests, state, deadlines, proof packages | Go, PostgreSQL |
| Holder registry | Which components hold personal data of which kind, and how they erase | Configuration, versioned |
| Fact sheet generator | AI fact sheet and records of processing from configuration | Go; Markdown and PDF output |
| Review views | Read-only views for the review role | Served through K01 |

---

## 2. Holder registry

| Component | Personal data | Access (Art. 15) | Erasure (Art. 17) |
|---|---|---|---|
| K02 | Directory entry, names, delegations, standing orders, order key | Export of the person's directory entry, delegations, standing orders, agents | Row data key destroyed, order key ring `k02.order/<pseudonym>` destroyed, standing orders ended; pseudonym kept as tombstone |
| K01 | Sessions | Active sessions | Sessions deleted |
| K05 | Conversations | Export of conversations | Conversation keys destroyed |
| K09 | Objects whose content is about the person, as identified by the request (e.g. the person's own mailbox items, documents they own) | Search by the person's identifiers in their own items | Objects erased (K09 LLD 3.4), derivatives invalidated |
| K12 | Personal store, run records | Export of personal entries | User ring destroyed; run records' references removed |
| K13 | Personal parts of entries | Audit package with personal parts for this person (approval needed) | Person-year keys destroyed (destruction certificates) |
| K16 | Usage records | Own usage | Rows deleted after budget period |
| K18 | Keys only | Certificates | Executes destructions, issues certificates |

From stage 2 (each new LLD adds its row here in the same pull request):

| Component | Personal data | Access (Art. 15) | Erasure (Art. 17) |
|---|---|---|---|
| K01 | Inbound request inbox and log of the person's agents; requests the person sent | Export of own inbox, log and sent requests | Rows deleted; requests sent to others stay with the receiver as the receiver's record |
| K04 | Directory listing of the person's instance (handle, display name) | Own listing | Listing removed with the instance |
| K06 | Session records (input, plan, answer hash, delivered results) | Export of own sessions | Session payloads deleted; hashes in K13 stay |
| K07 | Run state and step outputs of runs the person started or took a task in | Export of own runs and tasks | Outputs of own runs deleted; tasks in others' runs pseudonymised |
| K11 | Declarations with content (e.g. mail text) where the person is principal or recipient | Export of own declarations | Content deleted after the evidence period; parameter hashes stay |
| K21 | Incidents naming the person (reporter, affected) | Incidents about or by the person | Personal fields removed; incident stays for the agent's record |
| K01 front (stage 3, ADR-0027) | Conversations, transcripts and voice recordings of external parties; bound customer reference | On request by reference after E1 verification | Deleted at retention end (default 90 days, call audio 30 days) or on request; partners' registrations kept for the contract term. Call transcripts and audio exist only with the caller's consent and `front.call-recording` on (ADR-0029); caller numbers only as keyed hashes, except in a callback task. Credential bindings (reference, public key, name, dates; ADR-0031) in the platform store are listed and erased by reference after E1; bindings in the CRM store belong to the operator's CRM |

Third-party documents that merely mention a person are not erased automatically; they are listed for the controller's decision (K09 erasure on request).

---

## 3. Request flow

1. The person (via K01) or the data protection officer (on behalf of a person) opens a request; identity is the person's K02 identity; requests by others need the DPO role.
2. K17 writes `k17.request` to K13 and publishes `k17.request.opened` with the person's pseudonym and the kind.
3. Each holder acts and calls `POST /v1/requests/{id}/confirmations` with its result (export file reference, or erasure with evidence references and destruction certificates). Nobody is signed in then, so holders call on their own account with purpose `system.data-requests`.
4. When all holders have confirmed, K17 assembles the **proof package**: request, confirmations, destruction certificates, K13 evidence references and an audit package covering them; signed via K18. For access requests, the export is delivered to the person in K01 (encrypted download, 7 days).
5. Deadline: one month (GDPR Art. 12(3)); K17 alerts after 14 days if holders are missing.

### 3.1 Legal hold

A legal hold keeps a person's data that the controller needs for the establishment, exercise or defence of legal claims (GDPR Art. 17(3)(e)), e.g. during litigation or an authority's investigation.

1. A person with the K03 role `k17.legal-hold` (typically legal counsel or the DPO) proposes a hold: case reference, persons, holders, review date (`POST /v1/legal-holds`). A **second** person with the same role confirms; never the proposer. Release works the same way with two people. Each change is evidenced (`k17.legal-hold`); the case reference stays in K17.
2. While a hold is active, K18 refuses destructions of the held persons' rings (`k12.user/<p>`, `k13.person/<p>/<year>/<class>`) for reasons `data_subject_erasure` and `retention_end`; K13 skips retention destruction of held person rings; holders listed in the hold do not delete under retention rules. Every holder asks `GET /v1/legal-holds?pseudonym=` before it deletes; without an answer it keeps the data.
3. An erasure request for a held person is answered within the deadline: data outside the hold is erased; for held data the person is told that it is kept under Art. 17(3)(e), without the case details. When the hold is released, the erasure completes and the proof package follows.
4. Holds have a review date (default 6 months); K21 raises an obligation when it passes.
5. Deletions in source systems (e.g. mail in Microsoft 365) are the source's matter; a hold in Mycelvion does not stop them, and the guide tells the customer to set the source's own hold.

---

## 4. Review role and fact sheet

- **Review role** (`k17.reviewer`): K03 role with `audit.read` on configuration objects only: policy sets, purposes, data classes, model catalogue and routing rules, budgets and limits, retention settings, dashboards (aggregated, minimum 5 people), fact sheet, change history of these objects. Baseline policy forbids access to conversations, personal stores, usage per person and personal parts of evidence.
- **People-related agents** (ADR-0026): admission waits for the review role's approval (works council, employees' trustee or equivalent) and a completed DPIA from the K17 template; the fact sheet lists the agent, its availability-only purpose and the boundary.
- **Change notification:** configuration changes flagged `co_determination` (K03 LLD 5.2) notify the review role and can require its approval before activation (installation setting).
- **AI fact sheet:** generated on every configuration change: purpose of the system, models and providers (with location), data classes per provider, human oversight (delegations, autonomy levels, approvals), limits of the assistant (abstention, status), retention, contacts. Serves transparency duties under the EU AI Act for deployers and information duties under GDPR Art. 13/14 as input; the customer adapts wording.
- **Records of processing:** one record per purpose from the K03 purpose catalogue, with legal basis, data classes, recipients (providers from K10), retention.

---

## 5. Pilot mode

Installation setting with start and end date and pilot groups. Effects: K03 policy limits access to pilot groups; K01 banner and fact sheet link; K15 measures pilot targets daily. Leaving pilot mode is a configuration change with evidence.

---

## 6. Legal frame

Mycelvion is built by INIDIN OÜ under Estonian and EU law. Relevant: GDPR, the Estonian Personal Data Protection Act, the EU AI Act. National co-determination rules apply on the customer's side (e.g. German works council rights for systems that can monitor employees); K17 supplies the role and the information such agreements need, but does not encode a specific national law.

**Attestation records.** Confirmations of mandatory information and training (K07 LLD 5.1) are processed under purpose `compliance-attestation` (GDPR Art. 6(1)(c), e.g. the deployer's AI literacy duty under EU AI Act Art. 4) and are held by the customer's LMS or HR system, not by Mycelvion; K17's records of processing list that recipient. Campaign counts in K07 are not personal data at group sizes of 5 or more.

---

## 7. Tests

Complete erasure across all holders with proof package verification by the K13 verifier; legal hold blocks destruction and retention, needs two people for set and release, erasure during a hold answers in time; access export completeness; review role cannot reach individual data; fact sheet changes with configuration; deadline alerts.

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L17-1 | Identifying documents "about" a person in K09 | Own items automatically; others listed for decision |
| L17-2 | Approval workflow for personal parts in audit packages | Two people (DPO and one other role), evidenced |
