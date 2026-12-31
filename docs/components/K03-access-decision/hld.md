# K03 Access decision: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.2 (purposes of components; interfaces and consumers as in the contracts) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K03, 3.1, 3.3, I-04, I-05, I-06, I-13, I-15, I-16, I-18, I-19; [ADR-0004](../../decisions/ADR-0004.md), [ADR-0005](../../decisions/ADR-0005.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0017](../../decisions/ADR-0017.md) (O-01, O-02); analysis 2.4 and 2.6 (Custos), 3 (Actarius), 4.2 (Mnemosarch); [K02 LLD](../K02-identity/lld.md), [K13 LLD](../K13-evidence-chain/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K03 answers one question for every crossing: **may this principal, through this actor, for this purpose, do this action on this resource?** It is the single place where authorisation is decided. The crossings (K09, K10, K11) and access (K01) enforce the answer; they never decide on their own.

## 2. Responsibility

- **Decisions** by role, attribute, relationship and purpose, in a **fixed order of checks** (Custos pattern). Deny beats allow (I-05).
- **Delegated access:** for agents, the effective right is the intersection of the person's right, the delegation and the agent's admission (I-16). The agent never acts with its own rights.
- **Per-hit checks** for retrieval: K09 sends its hits in batches and K03 decides per hit immediately before release (I-04).
- **Catalogues:** the **purpose catalogue** (values of the `Mycelvion-Purpose` header, also those of calls a component makes on its own account) and the **data class catalogue** (I-19). Both belong to K03 and are read by every component.
- **Policies:** versioned, signed policy sets with an owner. A baseline set shipped with the product cannot be weakened by customer policies. Changes need a second person and are evidenced before they take effect.
- **Roles from the rulebook** (O-02, ADR-0017): roles such as `payment.approve` are K03 policies, not rulebook entries.
- **Explanation:** every decision carries rule IDs and the policy version; authorised reviewers can see, per transaction, the rules of K03, K16 and K11 together (ADR-0017).

## 3. Boundaries

- K03 decides **whether** something may happen, not **what the content may be**. Content rules stay in the K11 rulebook (I-18, ADR-0005). Limits and budgets are K16 (O-02).
- K03 does not issue tokens. It neither stores identities nor delegations; it reads them from K02.
- K03 does not refer to a person. Referral is a result of the rulebook (K11). K03 answers allow or deny; a dependency failure is a halt, not a denial.
- K03 does not hold the access rights of source systems. K09 indexes them with each item, or the source checks itself (live retrieval). K03 evaluates the indexed rights together with its own policies.
- Registry admission is managed by K04; K03 reads it as the third limit.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Single decisions, batch decisions per hit, explanation, catalogues, policy management | `k03.decision.v1` (OpenAPI, gRPC for batches) |
| Provided | Catalogues of purposes, data classes and delegation scopes | `k03.catalogues.v1` (YAML, served by the API) |
| Provided | Entity model of the policies | `k03.policy-schema.v1` (Cedar schema) |
| Provided | Events: policy set changed, catalogue changed | `k03.events.v1` (AsyncAPI) |
| Used | Facts about principals and delegations, revocations | `k02.identity.v1`, `k02.events.v1` |
| Used | Agent and model admission | `k04.registry.v1` |
| Used | Evidence for every decision and policy change | `k13.evidence.v1` |
| Used | Halt state | `k14.halt.v1` |
| Used | Signing and verifying policy sets | `k18.key-service.v1` |
| Used | Which operator features are on (ADR-0028) | `k18.features.v1`, `k18.events.v1` |

## 5. Dependencies

K02, K13, K14, K18; K04 for agents and models. Consumers: K01, K02, K04, K05, K07, K09 to K14, K17, K18, K19.

## 6. Invariants carried by K03

| Invariant | K03's contribution |
|---|---|
| I-04 Rights and purpose per hit | Batch endpoint decides each hit separately, with the policy version of that moment |
| I-05 Deny beats allow | Evaluation semantics: any matching `forbid` wins; no `permit` means deny |
| I-06 Only people delegate | Delegated access only via a delegation from a person; baseline forbids agent-to-agent |
| I-13 Personal store | Baseline forbids access to another person's personal store, including for admins |
| I-15 Areas separated | Baseline forbids every decision across areas |
| I-16 Three limits | Fixed order: person's right, delegation, admission |
| I-18 Authorisation before behaviour | K03 is always asked before the K11 rulebook; never the other way |
| I-19 Data class before routing | Data class catalogue; decision `model.use` per data class for K10 |
| I-03 No proof, no crossing | Every decision has an evidence entry before the answer is final |

## 7. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K03-D1 | **Own decision service in Go** with **Cedar** (`cedar-go`, Apache-2.0) as the evaluator for policies | Cedar has deny-overrides built in (I-05), a typed schema, and policies that can be analysed; in-process evaluation keeps per-hit checks fast. OPA/Rego stays the evaluator for content rules in K11 (O-01), where its generality is needed |
| K03-D2 | **Fixed order of checks** around the policy evaluation (context, halt, principal, delegation, admission, purpose, policies) | Custos pattern; the steps that are not configurable are code, not policy |
| K03-D3 | **Baseline policy set** signed by the product release, plus customer sets per area that can only add | Customers cannot accidentally open cross-area or personal-store access |
| K03-D4 | **Relationships from data, not from a separate graph store** in stage 1: indexed source rights come with each hit; groups and delegations from K02 | Avoids a second copy of source permissions; OpenFGA (CNCF) is the candidate if relationships beyond that are needed (LLD open point) |
| K03-D5 | **Policy change and evidence in one step:** a policy set is active only after its K13 entry exists, and every decision names the version | Custos pattern; reproducible decisions |
| K03-D6 | **Batch per hit via gRPC**, single decisions via REST and gRPC | Per-hit checks for retrieval need low latency at high volume (interface catalogue rule for gRPC) |

## 8. Risks

| Risk | Countermeasure |
|---|---|
| K03 outage stops all crossings | ≥ 3 instances, stateless, policies and facts in memory; crossings halt rather than allow |
| Wrong policy opens access | Baseline cannot be weakened; four-eyes; schema validation; test cases per policy set must pass before activation; shadow mode |
| Stale facts (revocation not yet seen) | Facts cache ≤ 10 s, K02 revocation events invalidate at once; tokens live ≤ 5 min anyway |
| Per-hit latency in retrieval | In-process evaluation, batches of up to 1,000 hits, p99 target in LLD |
| Denials reveal hidden content | Uniform denials; denied hits are dropped silently by K09, not counted (Mnemosarch pattern) |
