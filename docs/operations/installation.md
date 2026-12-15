# Installation and onboarding guide

| | |
|---|---|
| **Version** | 15 Dec 2026, draft 0.2 (operator feature switches: R-15, step 9) |
| **Scope** | Stage 1 installation at sites A (Azure), B (customer data centre) and C (operated by INIDIN OÜ) |
| **Checked by** | Readiness check of K18 ([K18 LLD 5.5](../components/K18-keys-package-operations/lld.md)) |

This guide lists what a customer must bring, the order of steps, who does each step and where its result is evidenced. It is a checklist, not a tutorial: details live in the component LLDs it links.

Owners: **C** customer IT, **S** customer security officer, **I** INIDIN OÜ (site C, or support at A and B), **P** partner if one installs for the customer.

---

## 1. Prerequisites

Each line is one item of the readiness check (`R-xx`). "Site" says where it applies.

| ID | Prerequisite | Site, profile | Owner | Reference |
|---|---|---|---|---|
| R-01 | Kubernetes cluster (AKS at A, own cluster at B) or one to three VMs for k3s (profile `small`) | all | C (I at C) | K18 LLD 5.1, 5.4 |
| R-02 | Key store: Azure Key Vault Managed HSM, PKCS#11 HSM, OpenBao (profile `small` only) or Sigillarch | all | S | K18 LLD 4.4 |
| R-03 | S3-compatible object storage; storage classes for PostgreSQL (CloudNativePG) | all | C | K18 LLD 5.1, 6.2 |
| R-04 | DNS names and a TLS certificate for the edge (`k01.edge-tls`, public or company CA) | all | C | K18 LLD 3 |
| R-05 | Egress allow-list: IdP, model providers, sources, time-stamping service, package registry (not for the offline package) | all | C, S | K18 LLD 6.3 |
| R-06 | Contract with a qualified time-stamping service on the EU Trusted List | all | C | K13 LLD, ADR-0006 |
| R-07 | Model access: provider contracts with keys in the key store, or GPU nodes for local models | all | C | K10 LLD |
| R-08 | IdP that speaks OIDC or SAML; SCIM 2.0 where available; AD or LDAP through the bundled Keycloak | all | C | K02 LLD 6.1, 6.2 |
| R-09 | IdP groups: departments and teams as groups, areas only for strict partitions such as legal entities (ADR-0024); first administrator group per area, group-to-area mapping by group object id, group "standing orders enabled" (stage 2) | all | C | K02 LLD 6.3, 7.3 |
| R-10 | Microsoft 365 (if used): app registrations of K09 and K11, admin consent, `Sites.Selected` grants per site | all with M365 | C | K09 LLD, K02 LLD 5.6 |
| R-11 | Exchange Online RBAC for Applications: management scope built from the group "standing orders enabled" (stage 2, scheduled work) | all with M365 | C | K02 LLD 5.6 |
| R-12 | Air-gapped machine and two people for the installation root ceremony | A, B (I at C) | S | K22 LLD |
| R-13 | GitOps repository for configuration and policy sets, with protected main branch and review | all | C | ADR-0017 |
| R-14 | Works council or employee representatives informed; DPIA started (K17 templates) | all | C | K17 LLD |
| R-15 | IdP group for `feature-admins` per area (operator feature switches, ADR-0028); the operator knows that every switchable feature starts off and who decides on it | all | C | K18 LLD part 2 |

## 2. Steps

| Step | What | Owner | Evidence |
|---|---|---|---|
| 1 | Download the signed package or the offline package; verify cosign signatures and SBOM | C (I at C) | `k18.update` (phase `completed`) on first start |
| 2 | Root ceremony offline; certify the component issuing CA | S, two people | ceremony record (paper, signed by both); `k22.trust-bundle` on first start |
| 3 | Create single-use enrolment credentials per component; install the chart with profile, site and customer values | C | `k22.certificate` (`issued`) per component |
| 4 | Cold start in the order K22, K18, K13, K02, then the rest; each component enrols and gets its certificate. No component needs a token before K02 runs | automatic | `k22.certificate` per component; first `k13.timestamp` |
| 5 | Configure the IdP connection: pinned channel, capability class, group-to-area mapping by object id, first administrator groups | C | commit in the GitOps repository; first `k02.reconcile` |
| 6 | Configure sources (K09), models and routing (K10), budgets (K16), the time-stamping provider (K13) | C | commits in the GitOps repository; `k10.catalogue` |
| 7 | Run the readiness check (section 3) | C | `k18.readiness` |
| 8 | First administrator signs in through the IdP; a test person asks a test question | C | `k02.sign-in`, `f.question` |
| 9 | A member of `feature-admins` opens the administration view "Features" per area, reads the catalogue with its legal points and hard limits, and either leaves the features off or activates the ones the operator has decided on (K18 LLD part 2, 4.3) | C | `k18.feature` (`activated`) for each activation; `k18.readiness` records the review |

**First administrator.** There is no built-in super-admin. Administrator roles come only from IdP groups mapped per area (K02 LLD 7.3). Until a mapping exists, nobody can administer the installation; a mistaken mapping is fixed in the GitOps repository, never in the running system. Break-glass is K14 with four eyes.

## 3. Readiness check

`mycelvion-installer readiness` (K18 LLD 5.5) runs after step 6 and on demand. It reports pass or fail per item, never a single "ready" without the list.

| Check | Pass when |
|---|---|
| R-01 to R-05 | Cluster reachable, key store answers a test signature, object storage writable, edge certificate valid for ≥ 30 days, every allow-listed host resolves and answers |
| R-06 | A K13 checkpoint carries a qualified time stamp |
| R-07 | Each configured model answers a test prompt through K10 |
| R-08, R-09 | Discovery and trust anchor match the pin; each mapped group object id exists at the IdP; at least one administrator group has a member |
| R-10, R-11 | Each app registration has the consent it needs and no more (Graph permissions compared with the expected list); the RBAC scope exists (stage 2) |
| Chain | K13 writes, the last checkpoint is younger than its interval, no gap |
| Question path | A test person signs in and a test question is answered with citations and evidence |
| R-15 | The `feature-admins` group object id exists and has a member in every area; the feature list was opened per area after installation (review recorded). Passes whether features stay off or are on |

R-12 to R-14 are confirmed by a person in the check's report; the check cannot see them.

## 4. After installation

- Delegations and standing orders are off until the area's autonomy policy allows them (K02 LLD 7.3).
- Switchable features (people-related agents, manager absence view, outward-facing agents and their parts) are off until a member of `feature-admins` activates them per area (ADR-0028). A new area starts with all of them off.
- Updates follow K18 LLD 6.1; backups K18 LLD 6.2.
- Re-run the readiness check after every IdP or Microsoft 365 change.
