# Installation and onboarding guide

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.5 (TLS proxy in front of K01, R-04; connections of the database server, R-03; results of the readiness check, event transport and R-16, section 3; operator feature switches: R-15, step 9) |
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
| R-03 | S3-compatible object storage; storage classes for PostgreSQL (CloudNativePG), whose `max_connections` is at least the sum of `MYCELVION_<KNN>_DATABASE_CONNECTIONS` over all instances of all units with a database (10 for each instance and 50 for the engine of K07, if nothing else is set), and 10 more for administrators | all | C | K18 LLD 5.1, 6.2; [go-store](../../libs/go-store/README.md) |
| R-04 | DNS names and a TLS certificate for the edge (`k01.edge-tls`, public or company CA). As long as browsers do not accept a certificate with ML-DSA, a TLS proxy of the operator shows it, in front of K01. **The proxy must pass all headers `Sec-Fetch-*` on unchanged;** without them nobody can sign in (page `invalid.browser`) | all | C | K18 LLD 3; [K01 LLD part 4](../components/K01-access/lld-edge.md), 2 and 6 |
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
| R-16 | No credential in the configuration of a unit; K18 keeps every one of them (ADR-0038) | all | C | K18 LLD part 3 |

## 2. Steps

| Step | What | Owner | Evidence |
|---|---|---|---|
| 1 | Download the signed package or the offline package; verify cosign signatures and SBOM | C (I at C) | `k18.update` (phase `completed`) on first start |
| 2 | Root ceremony offline; certify the component issuing CA | S, two people | ceremony record (paper, signed by both); `k22.trust-bundle` on first start |
| 3 | Create single-use enrolment credentials per component, and one for the readiness check (`k18-installer`); install the chart with profile, site and customer values | C | `k22.certificate` (`issued`) per component |
| 4 | Cold start in the order K22, K18, K13, K02, then the rest; each component enrols and gets its certificate. No component needs a token before K02 runs | automatic | `k22.certificate` per component; first `k13.timestamp` |
| 5 | Configure the IdP connection: pinned channel, capability class, group-to-area mapping by object id, first administrator groups | C | commit in the GitOps repository; first `k02.reconcile` |
| 6 | Configure sources (K09), models and routing (K10), budgets (K16), the time-stamping provider (K13) | C | commits in the GitOps repository; `k10.catalogue` |
| 7 | Run the readiness check (section 3) | C | `k18.readiness` |
| 8 | First administrator signs in through the IdP; a test person asks a test question | C | `k02.sign-in`, `f.question` |
| 9 | A member of `feature-admins` opens the administration view "Features" per area, reads the catalogue with its legal points and hard limits, and either leaves the features off or activates the ones the operator has decided on (K18 LLD part 2, 4.3) | C | `k18.feature` (`activated`) for each activation; `k18.readiness` records the review |

**First administrator.** There is no built-in super-admin. Administrator roles come only from IdP groups mapped per area (K02 LLD 7.3). Until a mapping exists, nobody can administer the installation; a mistaken mapping is fixed in the GitOps repository, never in the running system. Break-glass is K14 with four eyes.

## 3. Readiness check

`mycelvion-installer readiness` (K18 LLD 5.5) runs after step 6 and on demand. A person starts it. It repairs nothing. Its report names every item with one of three results, never a single "ready" without the list:

- **pass**: everything that belongs to the item was seen and is right;
- **fail**: something is wrong or missing, with the place and the exact cause;
- **unknown**: the check could not see everything. That is not a pass: somebody has to look.

| Check | Pass when |
|---|---|
| R-01 | Every unit of the installation answers under its own name and is ready |
| R-02 | The key store signs, and K18 serves all purposes with it |
| R-03 | The database answers under its own name and lets nobody in without a password; the object storage can be written |
| R-04 | The public address shows a certificate for its name that is valid for ≥ 30 days |
| R-05 | Every allow-listed host resolves and answers |
| R-06 | A K13 checkpoint carries a qualified time stamp |
| R-07 | Each configured model answers a test prompt through K10 |
| R-08, R-09 | Discovery and trust anchor match the pin; each mapped group object id exists at the IdP; at least one administrator group has a member |
| R-10, R-11 | Each app registration has the consent it needs and no more (Graph permissions compared with the expected list); the RBAC scope exists (stage 2) |
| R-12 to R-14 | A person confirms them and says where the record is; the check cannot see them |
| R-15 | The `feature-admins` group object id exists and has a member in every area; the feature list was opened per area after installation (review recorded). Passes whether features stay off or are on |
| R-16 | No configuration of a unit contains a text that looks like a credential |
| `chain` | K13 writes, a new checkpoint contains what it wrote, and no gap in the time stamps is open |
| `events` | The event transport answers under its own name and refuses everybody without rights there; every unit has the rights of its contracts |
| `question-path` | A test person signs in and a test question is answered with citations and evidence |

## 4. After installation

- Delegations and standing orders are off until the area's autonomy policy allows them (K02 LLD 7.3).
- Switchable features (people-related agents, manager absence view, outward-facing agents and their parts) are off until a member of `feature-admins` activates them per area (ADR-0028). A new area starts with all of them off.
- Updates follow K18 LLD 6.1; backups K18 LLD 6.2.
- Re-run the readiness check after every IdP or Microsoft 365 change.
