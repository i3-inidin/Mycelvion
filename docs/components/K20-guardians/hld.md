# K20 Guardians: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.3 (one guardian per tool, K20-D5; memory of its own, K20-D6; state of a token from K19; guardians hold no credentials, ADR-0033) |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K20, I-17; [ADR-0005](../../decisions/ADR-0005.md), [ADR-0014](../../decisions/ADR-0014.md); analysis 3.3, 3.6, 3.7 (Actarius guardian and its gaps); [K11 LLD](../K11-action-gateway/lld.md), [K19 LLD](../K19-token-service/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

Guardians are the **last barrier** in front of target systems. Independently of the action gateway, they check that every action carries a valid action token and a matching execution receipt, and that its content breaks no prohibition. They may only restrict, never allow.

## 2. Responsibility

- Verify the action token (signature via K19's keys, expiry, epoch, revocation) and the execution receipt (signature via K11's keys, token reference, target, content hash recomputed from what actually passes).
- Check content against the rulebook's **prohibitions** with an independent detector implementation.
- Enforce guardian **limits** (e.g. sends per agent and recipient domain per period).
- **Probes** every 15 minutes: test actions that must be blocked.
- Publish the **detection profile**: what is detected and what explicitly is not.
- Report blocks and failed probes to K21.

## 3. Boundaries

- A guardian never turns a block into an allow and never executes anything itself.
- It holds no credentials: it is a transparent proxy that forwards, unchanged, what the sender (K11, or `k01-front` for code messages) puts in the request (ADR-0033). It has no access to K11's database.
- It does not replace K11's checks; it repeats the essential ones independently.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Proxy endpoints per protocol (Microsoft Graph, SMTP, REST), Envoy `ext_authz` service | `k20.guardian.v1` (OpenAPI for the check API; protocols as their standards) |
| Provided | Detection profile, probe results | same contract |
| Provided | Answer to the sender when nothing was forwarded, or no answer came back | `k20.stop.v1` (JSON Schema) |
| Provided | Which requests the guardian takes for its tool | `k20.routes.v1` (JSON Schema) |
| Provided | Events: blocked, probe failed | `k20.events.v1` (AsyncAPI) |
| Read | Tool, targets, routes and limits of one guardian | `k20.configuration.v1` (JSON Schema) |
| Used | Verification keys | `k18.verification-keys.v1` (K19, K11 keys) |
| Used | State of a token: consumed, revoked, epoch | `k19.action-token.v1` |
| Used | Halts | `k14.halt.v1` |
| Used | Prohibition rule documents (signed) | `k11.action.v1`, verified by signature |
| Used | Evidence | `k13.evidence.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K20-D1 | **Own process, own deployment, own namespace and keys**, operated separately from K11 | Analysis 3.6: Actarius' guardian was in the gateway process ("shared") |
| K20-D2 | **Written in Rust** with its **own detector implementation**, tested against the same corpus as K11's Go detectors | Two independent implementations catch each other's gaps (N-version) |
| K20-D3 | **Three forms:** protocol proxy (Graph, SMTP, REST), Envoy `ext_authz` service, library for targets that integrate | A proxy sees only HTTP; translators per protocol map traffic back to typed actions |
| K20-D4 | **Fail-closed:** if keys, K14 state or rules cannot be loaded, the guardian lets nothing pass | Last barrier must not open on failure |
| K20-D5 | **One guardian per tool**, all of the same program with different configurations | What goes wrong at one tool stays there; the network lets each guardian reach one target; a small configuration can be read by the person who approves it |
| K20-D6 | **A database of its own** remembers used tokens and counts for the limits | Two instances must agree that a token is used up before one of them forwards, also after a restart. One statement in PostgreSQL does that; stores that copy to each other do it only with a protocol of their own |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Guardian bypassed | Network policy: target credentials only work through the guardian path (e.g. SMTP relay accepts only the guardian; Graph app access only from the guardian egress IP via conditional access). Where a target cannot enforce this, the residual risk is recorded for that target and H5 finds actions without a token (ADR-0033) |
| Detector gaps | Published profile; probes; differential tests with K11 |
| Guardian blocks legitimate traffic | Clear block reasons for the responsible person; K21 groups false positives |
