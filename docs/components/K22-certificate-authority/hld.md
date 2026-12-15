# K22 Certificate authority: high-level design

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.1 |
| **Build stage** | 1 (first component of the trust core) |
| **Sources** | [HLD 0.5](../../01-high-level-design.md) K22, I-22, I-23; [ADR-0020](../../decisions/ADR-0020.md), [ADR-0021](../../decisions/ADR-0021.md), [ADR-0018](../../decisions/ADR-0018.md); Catenarch design (high-level design, hierarchy and naming plan, implementation handover) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K22 issues the certificates with which Mycelvion's components prove which component they are, and distributes the trust bundle that every component checks them against. It is built from Catenarch, a certificate authority developed in the same group of projects. Because K22 depends on no other Mycelvion component, no component has to check a credential that it, or a component depending on it, issued itself (I-23). That removes the cycle between K18, K02 and K13 that ADR-0020 describes.

## 2. Responsibility

- An **installation hierarchy** per installation: a root created at installation and kept offline, and an online issuing CA for components, both post-quantum (ML-DSA-65).
- **Component certificates** for mTLS: one URI name `spiffe://<installation>/<component>`, ML-DSA-65 key, 24 hours, renewed after 16 hours.
- **Enrolment** of a component's first certificate with a single-use credential, and **renewal** with the current certificate, each only for the component's own name.
- **Trust bundle** (signed manifest) and **revocation lists** for all components.
- Optionally, **person key certificates** that bind a person's order key (passkey and K18 key) to the immutable IDM subject (ADR-0020).
- Evidence of every issuance, renewal and revocation in K13 (`k22.certificate`, `k22.trust-bundle`), sent when K13 is available.

## 3. Boundaries

- K22 issues certificates; it does not decide permissions. Which component may do what is decided by the component that receives the call (K18 key rules, K03, K13 writer rules).
- K22 does not issue certificates for external endpoints reached by browsers (`k01.edge-tls`, public or the customer's CA) and does not replace the customer's own PKI.
- K22 never holds CA keys in its processes; they stay in its key store.
- K22 is part of the platform and its package. It can run on its own, but it is not a third product next to Mycelvion and Catenarch.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Enrolment, renewal, revocation, trust bundle, revocation lists | `k22.certificates.v1` (OpenAPI, subset of the Catenarch API) |
| Provided | Evidence entries | types `k22.certificate`, `k22.trust-bundle` in `k13.event-types.v1` |
| Used | Key store for CA keys (Sigillarch, OpenBao, PKCS#11 HSM, cloud key service) | directly, with its own credentials; **not** through the K18 facade |
| Used | Time (NTP) and its own SQL store | none |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K22-D1 | **Catenarch, built as a separate component from its own repository** at a pinned release, not copied into this repository | Catenarch has its own release gate and test vectors; copying would split its maintenance. ADR-0016 rules apply: same owner, AGPL-3.0, origin and commit named |
| K22-D2 | **CA keys in the key store directly**, in a partition of their own, not through K18 | K18 checks callers by K22 certificates; using K18 would bring the cycle back (I-23) |
| K22-D3 | **One post-quantum hierarchy per installation**, ML-DSA-65 throughout; no classical component certificates | ADR-0018: post-quantum mandatory between Mycelvion's own components |
| K22-D4 | **Short certificates, no online status for components**: 24 hours, revocation lists for the rare early revocation | A mistake lasts at most a day; status checks would add a runtime dependency to every call |
| K22-D5 | **Development stand-in CA** in profile `development` only, with the same contract, until Catenarch serves renewal by current certificate | ADR-0021; Catenarch's workload interface is in its release 2 |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| K22 unavailable | Certificates last 24 hours and renew after 16, so K22 can be down for up to 8 hours without effect; K15 alerts on a missed renewal |
| Issuing CA key compromised | Revoke the issuing CA under the offline root, issue a new one, all components re-enrol; procedure in the LLD |
| Catenarch not ready for production in time | Stand-in CA only in `development`; release of stage 1 waits for K22 (no classical or stand-in fallback in production) |
| Root key lost | CA keys are backed up only as the key store's own protected backup (Catenarch); a lost root means a new installation hierarchy and re-enrolment of all components, without data loss |
