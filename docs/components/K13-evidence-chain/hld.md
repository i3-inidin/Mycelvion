# K13 Evidence chain: high-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.2 (restore with evidence epochs, ADR-0032) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K13, 3.1–3.4, 4.4, I-03, I-09, I-12; [ADR-0006](../../decisions/ADR-0006.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0017](../../decisions/ADR-0017.md); analysis 3.7 (Actarius), 8.6 (Keyportis), 9.5 (Sigillarch); [K18 LLD](../K18-keys-package-operations/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

"One proof for everything" ([R1]). K13 records every decision, retrieval, action, key use and platform change without gaps. Every entry can be verified from outside without trusting the operator: it sits at a fixed position, cannot be changed or removed unnoticed, and its time is witnessed by a qualified time stamp under eIDAS.

## 2. Responsibility

- **Accept:** take entries from all components, validate them against the schema of their event type, and confirm only once they are durably written (I-03).
- **Chain:** every entry gets a sequence number and becomes a leaf of a Merkle tree (transparency log). This yields inclusion and consistency proofs.
- **Checkpoints:** at fixed intervals, sign the state of the tree (via K18) and have it witnessed by a qualified time-stamping service (ADR-0006).
- **Make personal data erasable:** personal parts are stored encrypted per person. When the key is destroyed, the content is gone while the entry stays verifiable (I-09).
- **Access and audit:** find entries by run, type, time and area; build audit packages for internal audit, customers, authorities and employee representatives (output 3).
- **Failure signal:** tell the crossings and K14 whether K13 can write. If K13 cannot write, the crossings halt.

## 3. Boundaries

- K13 does not judge anything. It does not decide on rights and does not detect anomalies (K03, K15 and K21 do).
- K13 stores **no content** of documents, answers or memory entries, only references and hashes. It records *which* memory entry was used, not its content ([R2]).
- K13 is not a tool for evaluating people. Per-person queries exist only for data subject access and erasure via K17 (I-12).
- Operational tracing and metrics belong to K15, not to the evidence chain.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Write entries (single and batched), read, search | `k13.evidence.v1` (OpenAPI and gRPC) |
| Provided | Checkpoints | `k13.checkpoints.v1`, notes per C2SP `tlog-checkpoint` |
| Provided | Inclusion and consistency proofs, tree tiles for verifiers | `k13.evidence.v1`, tiles per C2SP `tlog-tiles` |
| Provided | Audit packages | `k13.evidence.v1` |
| Provided | Events: checkpoint created, time stamp received, writing halted, heartbeat | `k13.events.v1` |
| Provided | Catalogue of event types with allowed fields | `k13.event-types.v1` |
| Used | Signing checkpoints, wrapping per-person keys | `k18.key-service.v1` |
| Used | K18 journal sections | `k18.events.v1` |
| Used | Qualified time-stamping service (RFC 3161, ETSI EN 319 422) | external |
| Used | Access decision for readers | `k03.decision.v1` |

## 5. Dependencies

K18 (keys, storage, package) and a qualified time-stamping service. The mutual dependency with K18 is resolved in the K18 LLD (4.6): K18 may sign checkpoints even while K13 accepts nothing. Without the time-stamping service, K13 keeps working and adds time stamps later.

## 6. Invariants carried by K13

| Invariant | K13's contribution |
|---|---|
| I-03 Nothing takes effect outside without proof | Confirmation only after a durable write; failure signal to crossings and K14 |
| I-09 Deletion propagates | Personal parts only encrypted; key destruction via K18 |
| I-12 No learning about people | No per-person queries or evaluations except data subject access and erasure |
| I-15 Areas separated | Area in every entry; readers see only their areas |
| Target "0 gaps" (ADR-0009) | Consistency proofs between all checkpoints; check after every restore |

## 7. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K13-D1 | **Transparency log** (Merkle tree, checkpoints and tiles per C2SP) instead of a plain hash chain | Inclusion proof for single entries without the whole chain; consistency proof between two states; widely used open formats and verification tools |
| K13-D2 | Implemented in **Go** on the **Tessera** library (Apache-2.0) | Proven implementation of tile-based logs; licence on the allow list; own code only for schemas, personal parts, time stamps and audit packages |
| K13-D3 | **One log per installation**, area as a field | One proof for everything; areas separated through read rights and index |
| K13-D4 | Checkpoint every minute, **eIDAS time stamp every 15 minutes** and on demand | Limits the cost of the time-stamping service; every entry is witnessed within 15 minutes |
| K13-D5 | **Fixed field list per event type** (Keyportis pattern); unknown fields are rejected | Prevents content or personal data from slipping into the evidence chain by accident |
| K13-D6 | Personal parts with a separate key **per person and year** from a K18 ring | Access and erasure per person; end of retention per year through destruction |
| K13-D7 | Replaceable time-stamping service; default a qualified provider from the EU trusted list, e.g. SK ID Solutions (Estonia) | eIDAS; customers can choose their own provider |

## 8. Risks

| Risk | Countermeasure |
|---|---|
| K13 becomes the bottleneck of all crossings | Batched writes, gRPC, several acceptor instances; target 95th percentile ≤ 50 ms |
| Content gets into the evidence chain | Fixed field lists, schema validation, tests with canary values |
| Operator rewrites history | Consistency proofs, external time stamps, optionally a witness at the customer |
| Time-stamping service fails or installation is offline | Stamps added later; audit package states the gap in the time proof |
| Loss of log data | Backup per K18; after restore, consistency check against the last witnessed checkpoint; if entries were lost, a new epoch confirmed by two people (LLD 6.1, ADR-0032) |
