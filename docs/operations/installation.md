# Installation and onboarding guide

| | |
|---|---|
| **Status** | Draft |
| **Scope** | Stage 1 installation at sites A (Azure), B (customer data centre) and C (operated by INIDIN OÜ) |
| **Checked by** | Readiness check of K18 ([K18 LLD 5.5](../components/K18-keys-package-operations/lld-operations.md)) |

This guide lists what a customer must bring, the one order of the steps, who does each step and how they see that it has worked. It is a checklist, not a tutorial: details live in the documents it links. It does not depend on what runs the units.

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
| R-09 | IdP groups: departments and teams as groups, areas only for strict partitions such as legal entities (ADR-0024); a group with members for every role that somebody needs (2.2), and the mapping of groups to roles and areas by group object id; group "standing orders enabled" (stage 2) | all | C | K02 LLD 3.4, 6.3, 7.3 |
| R-10 | Microsoft 365 (if used): app registrations of K09 and K11, admin consent, `Sites.Selected` grants per site | all with M365 | C | K09 LLD, K02 LLD 5.6 |
| R-11 | Exchange Online RBAC for Applications: management scope built from the group "standing orders enabled" (stage 2, scheduled work) | all with M365 | C | K02 LLD 5.6 |
| R-12 | Air-gapped machine and two people for the installation root ceremony | A, B (I at C) | S | K22 LLD |
| R-13 | GitOps repository for configuration and policy sets, with protected main branch and review | all | C | ADR-0017 |
| R-14 | Works council or employee representatives informed; DPIA started (K17 templates) | all | C | K17 LLD |
| R-15 | IdP group for `feature-admins` per area (operator feature switches, ADR-0028); the operator knows that every switchable feature starts off and who decides on it | all | C | K18 LLD part 2 |
| R-16 | No credential in the configuration of a unit; K18 keeps every one of them (ADR-0038) | all | C | K18 LLD part 3 |
| R-17 | The signatures of the package are checked before anything of it runs | all | C (I at C) | K18 LLD 5.2, 5.3 |
| R-18 | Every machine gets its time from a time server; the volumes of K13, K14 and the data stores are encrypted, because these units do not encrypt what they keep there | all | C (I at C) | K13 LLD, K14 LLD (deviations), K15 LLD |

## 2. Steps

There is one order. Each step says how whoever does it sees that it has worked, and which item of the readiness check (section 3) names it as long as it is not done. The other items are prerequisites: they are there before step 1. Do not go on when a step has not worked.

### 2.1 The order

| Step | Who | What | It has worked when | Item |
|---|---|---|---|---|
| 1 | C (I at C) | Download the signed package or the offline package. Check the signatures of images, SBOM and package | The verification accepts every signature. Keep its output | R-17 |
| 2 | S | Set up the key store with one partition for K18 and another one for K22, each with its own login, and with its audit log on ([k18-keys](../../services/k18-keys/README.md), "Operations") | The key store is unsealed, and each login reaches only its own partition | R-02 |
| 3 | S, two people | Hold the root ceremony without a network and certify the authority that issues the certificates of the components (K22 LLD 3) | Both have signed the record | R-12 |
| 4 | C | Set up database server, event transport and object storage. The database server lets somebody in only with a certificate and a password, with the method `scram-sha-256` in its rules. It gets one login of an administrator, whose password you put into a file; the event transport gets its configuration in step 5 | The object storage can be written. As soon as step 7 has started the two servers, they show certificates with the names `k18-database` and `k18-nats` and let nobody in without one | R-03, `events` |
| 5 | C | Write the settings of all units: addresses, the public address as `ISSUER`, and the documents of K02, K10 and K13, with the time-stamping service. `mycelvion-installer audiences` ([k18-installer](../../services/k18-installer/README.md)) writes the member `audiences` for that of K02, without which K02 does not start, and compares it. `mycelvion-installer transport` writes the configuration of the event transport, with the rights of each unit. All of it goes through a review into the repository and contains no credential | A unit does not start with a setting that it cannot use; its log names the setting | R-04, R-06, R-13, R-16, `events` |
| 6 | S | Have K22 issue a credential for the first certificate: one for **each instance** of each unit, for the companion of each program that is not ours, for the two servers of step 4, for the preparation (`k18-setup`) and for the check (`k18-installer`). Each one is valid once, for one name and for a week at most. Every unit also gets the bundle key from the package, never from K22 | There is a credential for every name. Each is gone after its first use | R-01 |
| 7 | C | Start K22 and the servers of step 4. Run `mycelvion-installer prepare` ([k18-installer](../../services/k18-installer/README.md)): it makes one database and one login for each unit that needs them, also for programs that are not ours, and the streams of the event transport. Name a file for its certificate (`-state`), because the credential is good for one start only. When `prepare` has returned 0, delete this file, which contains the private key of `k18-setup`, and the file with the password of the administrator, and take `k18-setup` out of the configuration of the event transport (signal `HUP`): it may delete every stream. Give each unit the password of its own login only. Then start everything (2.4). Give all instances of K14 `FORM=first-start` and the same `FORM_UNTIL`, at most 24 hours ahead, and take both settings away afterwards ([k14-halt](../../services/k14-halt/README.md), "Operations") | `prepare` returns 0. Every unit is ready. One that is not says for whom it waits. `k22.certificate` (`issued`) for each component, the first checkpoint of K13 | R-01, R-03, `chain`, `events` |
| 8 | C | First readiness check | R-01 to R-06, `chain` and `events` are not `fail`. R-07 to R-11, R-15 and `question-path` still wait for the steps below | – |
| 9 | C, administrator of the IdP | Register Mycelvion at the IdP with the address `<ISSUER>/v1/callback/<connection>`; the IdP reads the keys of K02 at `<ISSUER>/v1/client-keys`. Then enter the connection, its trust anchor and the groups for roles and areas in the document of K02, with a review, and start K02 again ([k02-identity](../../services/k02-identity/README.md)) | The health of K02 has no notice about the connection; first `k02.reconcile` | R-08, R-09 |
| 10 | A member of `model-admins` | Sign in through the IdP and add the first model provider. Check its address and location before: neither can change later, and another address is a new provider whose models K04 has to admit ([K10 LLD 5.1](../components/K10-model-gateway/lld.md)). This is **the first decision**: K03 allows it for the role, and the evidence chain has it | In one run: `k02.sign-in` (`success`), `f.access` (`model.manage`, `allowed`), `k10.catalogue` (`added`). A member of `auditors` finds them | R-08, `chain` |
| 11 | People with the role | Store the credentials of model providers and sources (`secret-admins`, with a sign-in that is at most 5 minutes old). Then enter the models and the routing rules (`model-admins`, also right after a sign-in), have the models admitted (`registry-admins`; a member of `model-admins` shows them the entry of the provider and the model, because they do not see the address, and they compare provider, version and location with what they admit), set the budgets (`cost-admins`) and connect the sources (`knowledge-admins`). For each area, a member of `feature-admins` reads the list of features with its legal points and leaves them off or activates what the operator has decided on (K18 LLD part 2, 4.3) | `k18.secret` (`created`), `k10.catalogue`, `k18.feature` for each activation | R-07, R-10, R-11, R-15 |
| 12 | C, a test person | Ask a test question. Then run the readiness check again | An answer with citations; `f.question`. The check names nothing that is still to do | `question-path` |

**The name of the installation** is `INSTALLATION` in the settings of every unit (step 5). It stays the same for good: an installation that is restored on other machines or at another site has to have the name it had before. The name is in every checkpoint and in the source of every entry of the evidence chain, and nothing can change it there. Under another name K13 halts with `consistency`, although nothing was changed. If `k13-checkpoint` has lost its database as well and the chain is in its first epoch, nothing halts: then no unit finds its own entries, and deletions, features that were switched off and secrets that were destroyed are not carried out again. So compare the name before the first start ([k13-acceptor](../../services/k13-acceptor/README.md), "Operations").

**First administrator.** There is no built-in super-admin. Administrator roles come only from IdP groups (K02 LLD 3.4, 7.3). Until step 9 is done, nobody can sign in or administer anything; that is why credentials, models, budgets and sources come after it. A mistaken mapping is fixed in the repository, never in the running system.

### 2.2 Roles that need people

The shipped rules of K03 know these roles. A role without a member means that nobody can do its work.

| When | Roles |
|---|---|
| From step 9 on | `halt-operators`; `halt-installation` with at least two people, because a release of the whole installation needs two; `auditors`; `policy-admins`; `secret-admins`; `model-admins` |
| From step 11 on | `knowledge-admins`, `cost-admins`, `feature-admins`, `area-admins`, `incident-admins`, `privacy-officers`, `registry-admins` |
| When the function is used | `reviewers`, `quality-admins`, `rule-admins`, `action-approvers`, `payment-approvers`, `legal-hold-officers` |

### 2.3 What is still open

No design or no program answers these points yet. Until then, an installation outside of development cannot go through the whole order.

- **What runs the units** is under discussion. The steps hold for every answer.
- **Enrolment through Catenarch** (step 6): only the stand-in of K22 for development creates credentials and issues certificates.
- **Certificates that nobody renews by itself:** those of the database server and the event transport (step 4), and those with which the key store and K22 show who they are before K22 issues any (step 2).
- **How to change the password of a login** (step 7): the installer makes one for each database and never replaces it. A change is not designed yet.
- **Three servers of the event transport** (step 5): the installer writes the configuration of one server. How several find each other is not designed yet.
- **Key stores** (step 2): built are OpenBao and one for development.
- **The IdP and browsers** have to accept the certificate of the public address, and K02 that of the IdP. Where one side cannot do ML-DSA, a TLS proxy of the operator stands between them ([K02 LLD part 4](../components/K02-identity/lld-sign-in.md), "Deviations").
- **Administration in K01** (steps 10 and 11): the views do not exist yet. The operations are there, in the contracts of K04, K09, K10, K16 and K18, for whoever has a token.

### 2.4 What becomes ready when

All processes can start at the same time: each waits for the ones it needs (HLD 5.2). They become ready in this order, so look at the first one that does not.

1. **K22**, with its key store and its database. Without it nobody has a name.
2. **K18** (`k18-keys`), with the key store. Without it nobody signs.
3. **K13.** Without proof, nothing passes a crossing.
4. **K14.** If K13 is missing 30 seconds after its start or K18 after 60, it begins with a halt of the system, which ends by itself after an observation.
5. **K02.** It starts without a connection to an IdP.
6. **K03**, then all others.

A unit that stood still for more than 24 hours, or whose certificate was revoked, needs a new credential (step 6).

## 3. Readiness check

`mycelvion-installer readiness` (K18 LLD 5.5) runs in steps 8 and 12 and on demand. A person starts it. It repairs nothing. Its report names every item with one of three results, never a single "ready" without the list:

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
| R-08, R-09 | Discovery and trust anchor match the pin; each mapped group object id exists at the IdP; every role of 2.2 that a new installation needs has a member |
| R-10, R-11 | Each app registration has the consent it needs and no more (Graph permissions compared with the expected list); the RBAC scope exists (stage 2) |
| R-12 to R-14, R-17, R-18 | A person confirms them and says where the record is; the check cannot see them |
| R-15 | The `feature-admins` group object id exists and has a member in every area; the feature list was opened per area after installation (review recorded). Passes whether features stay off or are on |
| R-16 | No configuration of a unit contains a text that looks like a credential |
| `chain` | K13 writes, a new checkpoint contains what it wrote, and no gap in the time stamps is open |
| `events` | The event transport answers under its own name and refuses everybody without rights there; every unit has the rights of its contracts |
| `question-path` | A test person signs in and a test question is answered with citations and evidence |

## 4. After installation

- Delegations and standing orders are off until the area's autonomy policy allows them (K02 LLD 7.3).
- Switchable features (people-related agents, manager absence view, outward-facing agents and their parts) are off until a member of `feature-admins` activates them per area (ADR-0028). A new area starts with all of them off.
- Updates follow K18 LLD 6.1; backups K18 LLD 6.2. What to do with a backup is in [Restore from a backup](restore.md); its section 1 has to be set up before the first day of work.
- **Before each update,** in this order:
  1. C runs `mycelvion-installer audiences` with the new package and the document of K02 (`-document`), adds what is missing, and lets the document go through a review. K02 reads it when it starts, so an old K02 that still runs is started again with it before the first new unit. What only the units of the release before need stays in it until they are gone.
  2. S has K22 issue a new credential for `k18-setup`, because each is good for one start.
  3. C runs `mycelvion-installer transport` with the new package, as in step 5. When the configuration is `different`, C keeps the old file and has a new one written. Into the new one go the rights that only the units of the release before need, because they run until they are replaced ([k18-installer](../../services/k18-installer/README.md), "Operations"). A unit whose certificate was revoked is taken out again.
  4. The file goes through a review. Then the event transport gets it, with the signal `HUP`. `transport` looks only at the file, never at the server.
  5. C puts the password of the administrator of the database server into a file again and runs `mycelvion-installer prepare` with the new package and the same directory of passwords, as in step 7. `rights on the event transport` has to be `right`; otherwise the server has not read the new file. It returns 1 when it names something that only the units of the release before need; that stays until they are gone. Anything else that is `different` has to be decided first.
  6. C takes `k18-setup` out of the configuration of the event transport again, with the signal, and deletes the file named by `-state` and the one with the password of the administrator. Each new unit gets the password of its own login.
  7. The new units start, one component after the other (K18 LLD 6.1). When the last old one is gone and nobody wants to go back, C takes the rights of the old units out, with the signal, and deletes what `prepare` has called needed by nobody. Going back needs the old file of the event transport.
- Re-run the readiness check after every IdP or Microsoft 365 change.
- **A halt of the key `k13.checkpoint` cannot be made good in this release** (K13 LLD 10, L13-8). K18 locks the key for good (K18 LLD 4.7), and from then on K13 signs no more checkpoints. The platform goes on working until `k13-acceptor` starts the next time. Then K13 takes no entries, and the whole installation halts. So after such a halt do not start `k13-acceptor` again, neither by hand nor with an update, and tell INIDIN OÜ at once ([README of k13-checkpoint](../../services/k13-checkpoint/README.md#operations)). Lock a key that has leaked all the same: whoever has it can sign checkpoints that look genuine.
- **When the evidence chain (K13) is away,** nobody can order or release halts in the application, after 15 minutes at the latest: without it nobody gets a token, and then K18 opens no session (I-03). Nothing has to be ordered, because K14 stops everything by itself after 30 seconds. Bring K13 back first (K13 LLD 7, after a loss of data 6.1). K18 and K14 go on by themselves as soon as K13 takes entries; a halt that people have ordered stays until they release it. Whoever has to be sure of more until then stops the unit concerned.
