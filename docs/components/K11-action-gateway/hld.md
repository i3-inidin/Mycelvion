# K11 Action gateway: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.3 (contracts of the rulebook, the decision, the adapters and the configuration, 4; outcome guarantees, ADR-0034) |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K11, 3.3, I-02, I-03, I-06, I-07, I-17, I-18; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0005](../../decisions/ADR-0005.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0015](../../decisions/ADR-0015.md), [ADR-0017](../../decisions/ADR-0017.md) (O-01, O-02); analysis 3 (Actarius), 9 (Sigillarch); [K03 LLD](../K03-access-decision/lld.md), [K16 LLD](../K16-costs/lld.md), [K19 LLD](../K19-token-service/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K11 is **crossing 3**: the only way an agent changes anything outside the platform (I-02). An agent declares a typed action; K11 has it authorised, limited, checked against the rulebook and, if needed, approved by a person; only then does K19 issue an action token, and K11 executes it exactly once and proves it.

## 2. Responsibility

- **H1 declare:** typed actions with parameters, target and purpose, from the agent's runtime.
- **H2 decide:** K03 (rights, delegation, admission) → K16 (limits) → **rulebook** (content, Actarius pattern) → approval if referred (ADR-0017 order).
- **Referral:** a person who is not the principal confirms with a justification; the agent declares again.
- **H3 release:** K19 issues the action token only on allow.
- **H4 execute:** verify token, recompute parameter hash, check content, check halt and clock, **consume before execute**, check halt again, execute in the user context or with own credentials, issue a signed **execution receipt**.
- **H5 verify:** an observer reconciles the targets' logs with tokens and receipts.
- Tool adapters (MCP, REST/OpenAPI, Microsoft Graph, SMTP) and **tool classes** by what the target can prove.
- Limit which personal memory entries reach which tool call.
- Findings to K21: rejected content, unresolved actions, reconciliation mismatches.

## 3. Boundaries

- Authorisation is K03's, quantities K16's, content K11's rulebook (I-18, O-02).
- Agents never receive target credentials.
- K11 does not sign with its own private key; K18 signs receipts and rulebook decisions.
- K20 guardians check independently after K11; K11 never relies on them.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Declarations, decisions, approvals, executions, rulebook administration | `k11.action.v1` (OpenAPI) |
| Provided | Action type catalogue with parameter schemas | `k11.action-types.v1` (YAML) |
| Provided | Rule documents, and what a rule sees | `k11.rulebook.v1` (JSON Schema) |
| Provided | Signed decision for K19 | `k11.decision.v1` (JSON Schema) |
| Provided | Execution receipt | `k11.receipt.v1` (JSON Schema) |
| Provided | Events: referrals, findings, unresolved, reconciliation, step token refused | `k11.events.v1` (AsyncAPI) |
| Inside | Decided actions from the gateway to its adapters | `k11.tool.v1` (OpenAPI) |
| Used | Tools, targets and domains, from the operator | `k11.configuration.v1` (JSON Schema) |
| Used | K03, K04 (admissions, manifests), K16, K19, K14, K13, K18, K02 (upstream assertions), K12 (recall filter) | their contracts |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K11-D1 | **Go service adopting the Actarius gateway** (ADR-0016) for declaration, decision, grant consumption and execution; new parts for K03/K16/K19 integration and user context | Actarius is Go and implements the core order; its gaps (analysis 3.6) are filled here |
| K11-D2 | **Rulebook stays OPA/Rego** in signed, versioned rule documents with three tiers (decision of 14 Dec 2026: keep both languages) | Actarius rules carry over; content rules need a general language |
| K11-D3 | **Detectors in code** produce facts for the rulebook (IBAN in five forms, recipient domains, attachments, amounts) | Rules stay readable; detection is tested separately; K20 implements its own detectors against the same corpus |
| K11-D4 | **Tool classes A/B/C** by what the target can prove; autonomy limited by class | HLD K11 |
| K11-D5 | **Unresolved instead of retry** after a crash between consume and acknowledgement; resolved by the tool's outcome guarantee (`idempotent`, `verifiable`, `unverifiable`), by a person where the target proves nothing (ADR-0034) | Never duplicate an action; never treat a missing log entry as proof |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Parameters changed after the decision | Parameter hash in token, recomputed by K11 and K20 |
| Agent splits a forbidden action into allowed parts | Limits in K16 across actions; rule "no re-declaration of a denied action with changed parameters"; K21 anomaly |
| Target executes without token | Credentials only in K11; H5 observer finds actions without token |
| Rulebook gap | Guardians (K20) check prohibitions independently; probes |
