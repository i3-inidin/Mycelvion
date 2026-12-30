# K19 Token service: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.2 (what comes from where 2, interfaces 4, lifetime K19-D3, epochs K19-D4, K03 is asked again K19-D5, calls without an access token K19-D6) |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K19, 3.3 (H3), I-03, I-16, I-17; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0017](../../decisions/ADR-0017.md), [ADR-0020](../../decisions/ADR-0020.md), [ADR-0034](../../decisions/ADR-0034.md), [ADR-0038](../../decisions/ADR-0038.md); analysis 2.6 (Custos `capability.v1`), 3.7 (Actarius grant), 9.3–9.4 (Sigillarch); [K11 HLD](../K11-action-gateway/hld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K19 issues the **action token**: the one-time permission for exactly one action, created only after authorisation (K03), limits (K16), the rulebook (K11) and, where needed, a human approval have agreed. Without it, no action reaches a target (I-17).

## 2. Responsibility

- Issue action tokens with the `capability.v1` fields: principal, agent, runtime key, purpose, action type, tool, target, and for writes the exact **parameter hash**, for reads a **frame with budget**.
- Take principal, agent, delegation, area and plan step from the verified access token, never from the request. What the token says about the action comes from the decision K11 has signed.
- Seal each token in the evidence chain **before** it is returned.
- Keep the lifecycle **reserved → consumed** or **invalid**, with atomic consumption.
- Revoke on request, on halt, on delegation revocation, and all open tokens after a restore.

## 3. Boundaries

- K19 does not decide; it verifies that the deciders agreed and records it.
- K19 holds **no private key**; K18 signs (key `k19.action-token`). It stores no token either.
- K19 does not execute; K11 does, after consuming the token.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Issue, consume, revoke, status, list of revoked tokens | `k19.action-token.v1` (OpenAPI) |
| Provided | Token claims | `k19.action-token-claims.v1` (JSON Schema) |
| Provided | Events: revoked tokens, new epoch | `k19.events.v1` (AsyncAPI) |
| Used | Decisions to verify | `k03.decision.v1`, `k16.budget.v1`, `k11.decision.v1` (signed by K11; K19 does not call K11) |
| Used | Signing, verification keys | `k18.key-service.v1` |
| Used | Evidence | `k13.evidence.v1` |
| Used | Halts | `k14.halt.v1` |
| Used | Tokens for the deciding components; what was revoked, closed, locked or restored | `k02.identity.v1`; `k02.events.v1`, `k18.events.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K19-D1 | **Own Go service**, fields from Custos `capability.v1`, lifecycle from the Actarius grant, adopting Actarius code where it fits (ADR-0016) | Analysis 9.4: Sigillarch is the signer below, not the issuer |
| K19-D2 | Token as **JWS (ML-DSA-65, RFC 9964)** with type `mycelvion-action+jwt` (post-quantum by default, ADR-0018); parameters bound by **SHA-256 over RFC 8785 canonical JSON** | Verifiable by K11 and K20 independently; canonical form avoids hash disagreements |
| K19-D3 | **Lifetime at most 180 s**, by action type and plan step often less; writes single use; reads may be multi-use within the frame | ADR-0020 |
| K19-D4 | **Consumption ledger in PostgreSQL** with compare-and-set; every loss of the ledger begins a new **epoch** that invalidates all older tokens. K19 finds a loss itself, by comparing with its entries in K13 | Exactly-once consumption; Actarius "revoke all after restore" |
| K19-D5 | **K19 asks K03 again**, with the question K11 has asked | A decision of K03 cannot be looked up; K19 believes no other component about it, and a right withdrawn meanwhile counts |
| K19-D6 | **Only the issue needs an access token**; to consume, revoke and read, the certificate of the caller is enough | These have to work when the access token is over or K02 is down (I-23) |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Token issued without valid decisions | K19 verifies the signature of K11 (at most 60 s old, same principal, agent, step and action) and asks K03 and K16 itself |
| Double execution | Atomic consumption before execution; unresolved instead of retry |
| Ledger loss on restore | New epoch: every token with an older epoch is invalid; attempts that had a token stay taken |
