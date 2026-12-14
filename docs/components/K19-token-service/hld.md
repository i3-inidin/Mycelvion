# K19 Token service: high-level design

| | |
|---|---|
| **Version** | 14 Dec 2026, draft 0.1 |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K19, 3.3 (H3), I-03, I-16, I-17; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0017](../../decisions/ADR-0017.md); analysis 2.6 (Custos `capability.v1`), 3.7 (Actarius grant), 9.3–9.4 (Sigillarch); [K11 HLD](../K11-action-gateway/hld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K19 issues the **action token**: the one-time permission for exactly one action, created only after authorisation (K03), limits (K16), the rulebook (K11) and, where needed, a human approval have agreed. Without it, no action reaches a target (I-17).

## 2. Responsibility

- Issue action tokens with the `capability.v1` fields: principal, agent, runtime key, purpose, action type, tool, target, and for writes the exact **parameter hash**, for reads a **frame with budget**.
- Take principal, agent and runtime key from the verified identity, never from the request.
- Seal each token in the evidence chain **before** it is returned.
- Keep the lifecycle **reserved → consumed** or **invalid**, with atomic consumption.
- Revoke on request, on halt, on delegation revocation, and all open tokens after a restore.

## 3. Boundaries

- K19 does not decide; it verifies that the deciders agreed and records it.
- K19 holds **no private key**; K18 signs (key `k19.action-token`).
- K19 does not execute; K11 does, after consuming the token.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Issue, consume, revoke, status | `k19.action-token.v1` (OpenAPI) |
| Provided | Token claims | `k19.action-token-claims.v1` (JSON Schema) |
| Provided | Events: issued, consumed, revoked | `k19.events.v1` (AsyncAPI) |
| Used | Decisions to verify | `k03.decision.v1`, `k16.budget.v1`, K11 rulebook decisions |
| Used | Signing | `k18.key-service.v1` |
| Used | Evidence | `k13.evidence.v1` |
| Used | Halts | `k14.halt.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K19-D1 | **Own Go service**, fields from Custos `capability.v1`, lifecycle from the Actarius grant, adopting Actarius code where it fits (ADR-0016) | Analysis 9.4: Sigillarch is the signer below, not the issuer |
| K19-D2 | Token as **JWS (ML-DSA-65, RFC 9964)** with type `mycelvion-action+jwt` (post-quantum by default, ADR-0018); parameters bound by **SHA-256 over RFC 8785 canonical JSON** | Verifiable by K11 and K20 independently; canonical form avoids hash disagreements |
| K19-D3 | **Default lifetime 5 min**, writes single use; reads may be multi-use within the frame | HLD K19 |
| K19-D4 | **Consumption ledger in PostgreSQL** with compare-and-set; restore bumps an **epoch** that invalidates all older tokens | Exactly-once consumption; Actarius "revoke all after restore" |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Token issued without valid decisions | K19 re-verifies decision references (same principal, action, parameters, age ≤ 60 s) |
| Double execution | Atomic consumption before execution; unresolved instead of retry |
| Ledger loss on restore | Epoch bump: every token with an older epoch is invalid |
