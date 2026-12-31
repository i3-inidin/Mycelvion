# Threat model: privileged administrators

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.1 |
| **Scope** | People with technical privileges over an installation: at the operator, at a partner, at INIDIN OÜ, and at the hosting provider |
| **Origin** | External architecture review of 16 Dec 2026 (no overall model for administrators with root access); continued by Yves on 16 Dec 2026 |

The component LLDs each name the threats in their own area. This document puts the threats from people with technical privileges in one place: what such a person can do, what the platform prevents, what it only detects, and what remains. The customer documentation takes its statements about administrators from here.

---

## 1. Actors

| ID | Actor | Typical privileges |
|---|---|---|
| A1 | Cluster administrator of the operator | `cluster-admin` on Kubernetes: reads secrets, execs into pods, reads pod memory, changes deployments, NetworkPolicies and Flux |
| A2 | Key store administrator | Administers the key store (Azure Key Vault, Vault, HSM) outside the K18 facade |
| A3 | Database and backup administrator | Reads and restores data stores and backups |
| A4 | Area or platform administrator in Mycelvion | Roles inside the platform (K03), such as source configuration, admission, feature switches; no technical access |
| A5 | INIDIN OÜ | Builds and signs the package; at site C runs the installation technically; at sites A and B gives support with access on request (K18 LLD 6.5) |
| A6 | Hosting provider | Physical and hypervisor access at site A (Azure) or the customer's data centre |

The operator is the organisation that runs the installation (glossary). Its own administrators are A1 to A4. An attacker who takes over such an account has the same privileges and is covered by the same rows.

---

## 2. Assets

| Asset | Where | Protection at rest |
|---|---|---|
| Originals, index and derivatives (K09) | Data stores of K09 | Per-object data keys under `k09.data` (K09 LLD 9) |
| Personal store (K12) | K12 store | Ring per person, unwrapped only with that person's token (I-13, K18 LLD 4.5) |
| Evidence chain (K13) | Tessera log, tiles, checkpoints | Signed checkpoints, time stamps, optional witness (K13 LLD 4) |
| Personal parts of evidence | K13 entries | Ring per person and year (K13 LLD 2.3) |
| Signing keys (tokens, checkpoints, journal) | Key store via K18 | Never leave the store, except K18-D7 (K18 LLD 4.11) |
| Policies, rulebooks, admissions, feature switches | K03, K11, K04, K18 | Signed versions with evidence; changes need four eyes where the LLD says so |
| Package and images | Registry, Flux | cosign signatures of INIDIN OÜ (K18 LLD 5.2) |

---

## 3. What a privileged administrator can do

The platform separates duties and makes changes visible. It does not protect data in use from a person who controls the machines it runs on. The table states this per threat.

| No. | Threat | Actor | Prevented | Detected | Residual risk |
|---|---|---|---|---|---|
| T-01 | Read content of a running component from pod memory, a debugger or a core dump | A1, A6 | No | Partly: `exec` and debug containers appear in the Kubernetes audit log, if the operator forwards it | Content in use is readable by whoever controls the node. Confidential computing is an open option (O-01) |
| T-02 | Read content at rest from a data store or backup | A3 | Yes, without key access: stores and backups are encrypted (`k09.data`, `k18.backup`) | Key use is in the K18 journal | Only together with A2 (T-03) |
| T-03 | Use keys in the key store directly, bypassing the facade | A2 | No | Partly: store access logs are taken into the K18 journal where the store supports it (K18 LLD 4.5) | With A3, can decrypt content and the personal store. Countermeasure: A2 must be different people from A1 and A3; HSM with quorum on request |
| T-04 | Read the personal store through the platform | A4 | Yes: no role unwraps a person's ring (I-13) | Each unwrap is in the K18 journal | None inside the platform; outside, T-01 and T-03 |
| T-05 | Change or delete evidence entries | A1, A3 | No in storage | Yes: the checkpoint service checks consistency before signing and halts K13 on a mismatch (K13 LLD 4); a lost or rewritten tree contradicts time stamps and witness cosignatures held outside (K13 LLD 4.3, 6.1) | Without a witness, an administrator who controls both the log and the time-stamping evidence could roll back unseen between two time stamps. A witness run by the customer's internal audit closes this |
| T-06 | Restore an old backup to undo deletions or hide entries | A3 | Partly: units repeat at their start the deletions that the evidence chain has (K18 LLD 6.2). K02 repeats nothing | Yes, when entries are lost: a new evidence epoch begins with `system.restore` (ADR-0032). If log and register come from the same backup, only a checkpoint kept outside shows it (K13 LLD 6.1). A restore of other databases while the chain is whole leaves no entry | What is lost in database and chain alike counts again until people repeat it, and so does every session, delegation and suspension that ended in K02 after the backup ([Restore](restore.md), 3) |
| T-07 | Change a policy, rulebook, admission or feature switch to allow something | A4 | Partly: four eyes for installation halts, feature switches, service account rights and allow-lists; signed versions | Yes: every change is an evidence entry with the acting people | Two colluding administrators |
| T-08 | Deploy a modified image or disable signature checks | A1 | Partly: Flux verifies cosign signatures (K18 LLD 7) | Partly: a changed Flux configuration appears in GitOps history, if the repository is protected | A1 can disable Flux. Countermeasure: protect the GitOps repository with reviews, forward the Kubernetes audit log to a store A1 does not control |
| T-09 | Issue a component certificate to impersonate a component | A1, A2 | Partly: enrolment credentials are single-use and need the installer; the issuing CA key is in the key store (K22 LLD 4) | Yes: every issued certificate is a `k22.certificate` entry | A1 with A2 can issue certificates; the evidence entry stays |
| T-10 | Read traffic between components | A1, A6 | Yes on the wire: mTLS with `X25519MLKEM768` | No | Inside a pod, as T-01 |
| T-11 | Exfiltrate data to the outside | A1 | Partly: egress only via the proxy and listed hosts (K18 LLD 6.3) | Partly: proxy logs | A1 can change NetworkPolicies and the proxy list |
| T-12 | INIDIN OÜ accesses an installation at site A or B | A5 | Yes outside approved windows: no permanent access (K18 LLD 6.5) | Yes: each access is a `k18.remote-access` entry, approved by the customer | During a window, A5 has A1's privileges; content and the personal store are still not readable through the platform (T-04) |
| T-13 | INIDIN OÜ ships a malicious update | A5 | Partly: updates are signed, versioned and evidenced; the customer can hold updates | Yes: `k18.update` entries, SBOM and provenance | Trust in the vendor's build pipeline remains; reproducible builds are an open option (O-03) |
| T-14 | Hosting provider reads memory or disks | A6 | At rest yes (encryption) | No | As T-01 |
| T-15 | Change policy sets in the database of K03: put an older version back, approve one alone, take a set out of force | A3 | Yes: K03 uses only rules that the evidence chain names as those in force, with two people behind them (K03 LLD 5.4) | Yes, within a minute: the area halts with `k03.halted.consistency`, and the health report names the difference | A3 can stop the decisions of areas that have rules of their own, but not change one. The policy administrators of the area bring it back. Together with A1, the program itself (T-08) |

---

## 4. Separation of duties

The rows above hold only if the operator separates these roles. The installation guide checks them in the readiness check where they can be checked technically.

1. **Key store administrators (A2) are not cluster or database administrators (A1, A3).** No person holds two of these roles.
2. **The evidence chain has an outside anchor.** Qualified time stamps every 15 minutes (K13 LLD 4.2); a witness run by the customer's internal audit is recommended for every installation with `confidential` or higher data.
3. **The Kubernetes audit log and the key store access log go to a store that A1 does not administer**, such as the customer's SIEM.
4. **The GitOps repository is protected**: changes need a review by a second person.
5. **Remote access by INIDIN OÜ** is approved per window by the customer and is evidenced (K18 LLD 6.5).

---

## 5. Statements for the customer documentation

- Mycelvion protects content and personal data at rest, on the wire and against every role inside the platform.
- It does not protect content in use against a person who controls the cluster nodes or the hypervisor. Such a person can read what a component processes at that moment.
- No administrator can change or delete evidence unnoticed, if time stamps are on and, for full protection, a witness outside the operator's administration countersigns checkpoints.
- Administrators of the key store are, together with database administrators, able to decrypt stored data. They must be different people from the cluster administrators.
- INIDIN OÜ has no permanent access to installations at sites A and B.

---

## 6. Open points

| No. | Point | Proposal |
|---|---|---|
| O-01 | Data in use (T-01, T-14) | Evaluate confidential computing (AMD SEV-SNP or Intel TDX node pools, confidential containers) for K09, K10 and K12 at site A; measure overhead in stage 0 |
| O-02 | Readiness check of separation of duties | Add checks for 4.1 and 4.3 where the key store and the SIEM expose them |
| O-03 | Vendor build pipeline (T-13) | Reproducible builds and a second build by the customer or a partner |
