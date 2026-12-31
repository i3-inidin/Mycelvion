# K09 Knowledge layer: high-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.2 (rights freshness by data class, ADR-0035) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K09, 3.1, 3.2, I-02, I-04, I-08, I-09, I-10, I-13, I-15; [ADR-0003](../../decisions/ADR-0003.md), [ADR-0015](../../decisions/ADR-0015.md), [ADR-0016](../../decisions/ADR-0016.md); analysis 4 (Mnemosarch), 8 (Keyportis, intermediary pattern); [K02 LLD](../K02-identity/lld.md), [K03 LLD](../K03-access-decision/lld.md), [K13 LLD](../K13-evidence-chain/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K09 is **crossing 1**: the only way knowledge enters the platform (path W) and the only way it is read (path F). It connects sources by open standard, keeps the originals authoritative, builds reproducible derivatives, and releases evidence only after rights and purpose have been checked per hit.

## 2. Responsibility

- **W1 connectors** per open standard: MCP, REST with OpenAPI, OData, Microsoft Graph, WebDAV, IMAP, Git, S3 and directories of files in stage 1. Each connector defines how it takes over access rights.
- **W2 source store:** the original with its revisions, authoritative (I-08).
- **W3 derivatives:** extracted text with anchors, full-text index, vector index, statements and glossary, each versioned with provenance to the originals.
- **F4 retrieval:** fixed query snapshot, hybrid search, per-hit decision by K03 immediately before release (I-04), evidence with exact text passages; live retrieval on the user's behalf in parallel.
- **Statements with status:** source, owners, validity, second review, relations (supports, contradicts, replaces).
- **Deletion** propagates to every derivative, including derivatives from several sources and learned entries (event to K12), and is reapplied after a restore (I-09).

## 3. Boundaries

- K09 does **not decide** rights; K03 does. K09 supplies the indexed rights per hit and enforces the result.
- K09 does **not write to sources**. Writing to external systems is an action through K11 (I-02). A write to shared knowledge (new statement by an agent) is also an action from stage 2.
- K09 does not call models directly. Embeddings and reranking go through K10 (crossing 2, I-02).
- K09 does not learn from content read (I-10); the experience store is K12.
- K09 does not keep users' personal memory; that is K12's personal store (I-13).

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Retrieval, objects and passages, statements, sources administration | `k09.retrieval.v1` (OpenAPI) |
| Provided | Ingest for connector workers | `k09.ingest.v1` (OpenAPI) |
| Implemented by connector workers | Sync, live search, fetch | `k09.connector.v1` (OpenAPI) |
| Provided | Events: original ingested and deleted, derivative invalidated, statement changed, step token refused | `k09.events.v1` (AsyncAPI) |
| Used | Per-hit decisions | `k03.decision.v1` (gRPC batch) |
| Used | Events about the models that K09 may use | `k10.events.v1`, `k04.events.v1` |
| Used | Access tokens, upstream user assertions for On-Behalf-Of | `k02.access-token.v1`, `k02.identity.v1` |
| Used | Embeddings, reranking | `k10.model.v1` (planned) |
| Used | Data keys | `k18.key-service.v1` |
| Used | Evidence | `k13.evidence.v1` |
| Used | Halt | `k14.halt.v1` (planned) |

## 5. Dependencies

K02, K03, K13, K18, and K10 for embeddings; events of K10 and K04 say when a model may be allowed that was not. Consumers: K05 (assistant), K06 (agent runtime), K12 (learning loop), K17 (access and erasure).

## 6. Invariants carried by K09

| Invariant | K09's contribution |
|---|---|
| I-02 Read only through crossing 1 | No other component holds source credentials for reading |
| I-03 No proof, no crossing | `w.ingest` before an original is visible; `f.retrieval.evidence` before a hit is released |
| I-04 Rights and purpose per hit | K03 batch decision immediately before release, against the query snapshot |
| I-08 Original authoritative | Derivatives are rebuilt from originals; every derivative names its originals and generator version |
| I-09 Deletion propagates | Deletion log, provenance-based invalidation, event to K12, replay after restore |
| I-15 Areas separated | Every original, derivative and index partition belongs to one area |

## 7. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K09-D1 | **Own knowledge service in Go** with specialised stores behind adapters: originals via the **S3 API**, metadata and statements in **PostgreSQL**, full text in **OpenSearch**, vectors in **Qdrant** | HLD "separate specialised systems per purpose"; all Apache-2.0 or PostgreSQL licence; each replaceable |
| K09-D2 | **Mnemosarch patterns, Mnemosarch as an optional adapter** for originals and full text, not a stage 1 dependency | Analysis 4.5/4.6: strong on originals, anchors and deletion, but single node, no vectors, no live retrieval |
| K09-D3 | **Connector workers as separate deployments** per source, with their own egress list | Least privilege for source credentials; a broken connector does not affect retrieval |
| K09-D4 | **Rights take-over defined per standard**; content whose rights cannot be taken over is not indexed, only retrieved live, unless an administrator maps it explicitly | ADR-0003 consequence; no silent over-sharing |
| K09-D5 | **Live retrieval via the intermediary pattern**: K09 exchanges the user's token (K02) or uses an On-Behalf-Of assertion; the source checks rights itself | ADR-0015, Keyportis P-04 |
| K09-D6 | **Query snapshot** and **three completeness values** only | Mnemosarch patterns; hidden hits are not revealed, not even by counts |

## 8. Risks

| Risk | Countermeasure |
|---|---|
| Over-sharing through incomplete rights take-over | K09-D4; rights freshness check; per-hit K03 decision; live retrieval preferred for sources with complex rights |
| Stale rights in the index | Delta sync and change notifications; rights version per object; pending revocations mark rights stale at once; maximum rights age per data class (24 h down to 15 min) with live checks for `confidential` and `restricted`; older or stale hits go live or are dropped (ADR-0035) |
| Deletion missed in a derivative | Provenance graph, invalidation by original, nightly consistency check, replay after restore |
| Source throttling (Microsoft Graph) | Respect `Retry-After`, per-tenant concurrency limits, delta queries, back-off |
| Index size and cost | Per-area partitions, tiered storage, embeddings only for allowed data classes |
