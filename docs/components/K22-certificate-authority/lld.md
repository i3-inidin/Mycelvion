# K22 Certificate authority: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.5 (how long a revocation takes, 5; name of the readiness check, 3; names of the units of K10, 3; first enrolment checks K22 before it sends the credential, 4) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k22-certificates.openapi.yaml`](../../../contracts/k22-certificates.openapi.yaml); evidence types `k22.certificate`, `k22.trust-bundle` in [`k13-event-types.operations.yaml`](../../../contracts/k13-event-types.operations.yaml) |
| **Upstream** | Catenarch repository (Go 1.27, AGPL-3.0): `contracts/openapi.yaml`, `profiles/`, design documents 10, 15, 17, 18 |

---

## 1. Building blocks

```mermaid
flowchart LR
  subgraph K22[K22 = Catenarch release]
    EF[Enrolment front] --> RA[Registration authority<br/>Mycelvion component RA]
    RA --> CORE[CA core]
    CORE --> SG[Signer guard]
    VA[Validation authority<br/>revocation lists] 
    BP[Bundle publisher]
  end
  SG -->|sign| KS[(Key store partition k22<br/>Sigillarch, OpenBao, PKCS#11, cloud)]
  C[Components K01 … K21] -- enrol, renew --> EF
  C -- trust bundle, lists --> VA
  C -- trust bundle --> BP
  ROOT[Offline root<br/>air-gapped, same release] -. transfer bundles on media .-> CORE
  CORE -->|k22.* entries, later| K13[K13]
  INST[Installer] -->|enrolment credentials| RA
```

| Block | Task | Source |
|---|---|---|
| Enrolment front | Parses requests, decides nothing | Catenarch |
| Registration authority | Decides which component may have which name; one RA per installation, limited to `spiffe://<installation>/*` URIs and profile `mycelvion-component` | Catenarch, configured by the Mycelvion package |
| CA core | Records the intent to issue before any signature | Catenarch |
| Signer guard | Verifies the order, rebuilds what is signed, only holder of key-store credentials | Catenarch |
| Validation authority | Serves revocation lists without a CA key | Catenarch |
| Bundle publisher | Signs and publishes the trust bundle manifest | Catenarch |
| Mycelvion adapter | Writes `k22.*` entries to K13 through an outbox, reports health to K15 | Small Go module in this repository (`components/k22-adapter`) |

## 2. How the code joins (ADR-0021)

- K22 is **built from the Catenarch repository at a pinned release tag**, as its own image with digest, SBOM and cosign signature, and enters the Mycelvion package like any other component (K18 LLD 5). Its source is not copied into this repository (K22-D1).
- ADR-0016 rules apply: same owner, AGPL-3.0 on both sides, the Catenarch release and commit are named in the package's component list.
- Mycelvion adds only configuration (profile, RA limits, hierarchy names) and the adapter in 1. A change Mycelvion needs in Catenarch is made in Catenarch and arrives with its next release.
- Catenarch's own release gate (independent review before production, SR-017) also gates K22 in production profiles.

## 3. Hierarchy and profile

| Level | Key | Validity | Where |
|---|---|---|---|
| Installation root | ML-DSA-65 | 20 years | Offline root kit on one air-gapped machine, key in its key store; used only at installation and for CA renewal or revocation |
| Component issuing CA | ML-DSA-65 | 2 years, renewed after 1 | Online, key in the K22 partition of the installation's key store |
| Component certificate | ML-DSA-65 | 24 hours, renewal after 16 | Component's memory and its pod's tmpfs volume |

Profile **`mycelvion-component`** (a variant of Catenarch's `workload` profile; Catenarch's own `workload` profile allows only classical keys): subject empty; exactly one URI name `spiffe://<installation>/<component>`, optionally the component's DNS service names; key ML-DSA-65 only; key usage `digitalSignature`; extended key usage `clientAuth`, `serverAuth`; default 86,400 s, maximum 86,400 s. The profile is pinned in the RA, so a request cannot ask for another.

Component names are the fixed list `k01` … `k22` plus registered sub-names (`k09-connector-<name>`, `k06-proxy`, `k10-adapter`, `k10-quality-runner`, `k11-adapter-<protocol>`, `k11-observer`, `k18-installer` for the readiness check, `k20-<translator>`; for the companion of a program that is not ours the name of the program, `k10-masking` or one per model server such as `k10-vllm`). The list ships with the package and is signed with it.

## 4. Enrolment and renewal

**First enrolment.**

1. At installation, and when a component is added, the installer asks the RA for a **single-use enrolment credential** per component name (valid ≤ 1 week, Catenarch limit), and puts it into that component's Kubernetes secret.
2. At start the component fetches the trust bundle, which is readable without a certificate, and verifies its manifest with the bundle key shipped in the package. It accepts K22's own certificate only if it chains to this bundle, is not on K22's list and names `k22`. Only then does it send anything else.
3. It generates its ML-DSA-65 key in memory, builds a CSR for its own name and calls `enrolWithCredential`. The credential is consumed; the secret is deleted by the component's init step. The answer carries certificate and chain.

**Renewal.** After 16 hours the component calls `issueCertificate` over mTLS with its current certificate; the RA accepts a CSR only for the name in that certificate and only with a new key. A component whose certificate has expired or was revoked cannot renew; it needs a new enrolment credential, which needs an administrator (L22-1).

**Start order.** K22 starts first, then K18, K13, K02 and the rest (HLD 9). K22 needs only its key store, its SQL store and time; it writes its K13 entries through its outbox once K13 is up.

## 5. Trust bundle and revocation

- Every component keeps the current trust bundle of the post-quantum hierarchy and refreshes it every 10 minutes; a new bundle is accepted only with a valid manifest signature.
- Revocation lists are refreshed every 5 minutes. A component that has had no fresh list for 1 hour refuses new mTLS connections from peers it has not seen within the last list period and reports `degraded` to K15; existing connections continue until the peer's certificate expires (at most 24 hours).
- **How long it takes** until no component takes a new connection with a revoked certificate: at most the 5 minutes between two fetches and the fetch itself, which may take 5 s for each list. A failed fetch waits for the next one, so each one adds 5 minutes. The stand measures this in every acceptance run (`stand check revocations`), and the summary of the run has the table. Measured on 31 Dec 2026 over 48 instances: half of them within 1 min 43 s, the last one after 3 min 54 s.
- Revocation reasons used: `keyCompromise` (suspected leak), `cessationOfOperation` (component removed), `privilegeWithdrawn` (K14 kill of a component or connector). K14 calls `revokeCertificate` with its own certificate; the RA allows K14 to revoke component certificates and nothing else.

## 6. Person key certificates (optional)

When a person enrols an order key (K02 LLD part 2, 7), K02 may ask K22 for a certificate under a separate **person** issuing CA that binds the passkey's and the K18 key's public keys to the person's pseudonym and the hash of the IDM's immutable subject, valid as long as the order key. Revocation of the order key revokes the certificate. This is off by default; it helps verifiers outside the platform check standing orders without asking K02.

## 7. Operations

| Item | Value |
|---|---|
| Instances | Enrolment front and validation authority ≥ 2; CA core and signer guard 2 (active and standby) |
| Store | PostgreSQL (CloudNativePG), its own database; the offline root uses Catenarch's embedded store |
| Key store | Own partition `k22` in the installation's key store, own credentials, not reachable by K18's facade and vice versa |
| Network | Ingress only from Mycelvion namespaces; egress only to the key store and K13 |
| Backup | Catenarch's own: backups encrypted under a key-store key, CA keys only in the key store's protected backup |
| Development profile | Stand-in CA (one ML-DSA-65 key in a file, same contract, fixed `development` root); refused at start in any other profile |

## 8. Failure cases

| Failure | Behaviour |
|---|---|
| K22 down | Components keep working up to 8 hours on current certificates; K15 alerts at the first missed renewal |
| Key store down | No issuance; same as above; Catenarch answers `503` and the component retries with back-off |
| K13 down | K22 keeps issuing; entries wait in the outbox (K22 is below K13 in the start order and must not halt with it) |
| Suspected compromise of the issuing CA | Offline root revokes it and certifies a new one; new bundle; all components re-enrol with new credentials. Whoever suspects it reports it through K01 about the component `k22`, which is an incident for operations (K21 LLD 2.4) |
| Clock skew | Certificates backdated 300 s (Catenarch); K15 watches NTP |

## 9. Security

- K22 depends on no other Mycelvion component for its decisions (I-23); the RA's limits allow only component names of this installation.
- CA keys never in Catenarch processes (signer guard and key store); no administrator of the Mycelvion platform can sign with them.
- Only the evidence of issuance leaves K22; private keys of components never do (they are created in the component).
- Post-quantum throughout (ADR-0018); classical certificates only for `k01.edge-tls`, which is not issued by K22.

## 10. Tests

| Level | Content |
|---|---|
| Contract | `k22.certificates.v1` against a Catenarch release in CI, and against the stand-in CA with the same cases |
| Integration | Cold start in the order K22, K18, K13, K02 with an empty installation; renewal; revocation by K14; bundle rotation |
| Negative | Renewal for another name; renewal with the same key; enrolment credential reused; certificate of another installation; expired certificate; stand-in CA in a production profile |
| TLS stacks | ML-DSA-65 certificates with `rustls`/`aws-lc-rs`, Go `crypto/tls` and OpenSSL 3.5 (K18 L18-6) |

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L22-1 | Renewal by current certificate and Kubernetes identity | Needs Catenarch's workload interface (release 2, slice 23); until then K22 runs only with the stand-in CA in `development`, and stage 1 production waits for it. Alternatively a Kubernetes service account token (audience `k22`) as the enrolment proof, which Catenarch lists as a workload authenticator |
| L22-2 | Profile `mycelvion-component` in Catenarch | Add it to Catenarch's profile set and its profile tests; it stays in the x509 family, so no new signer guard validator is needed |
| L22-3 | Person key certificates (6) | Decide with the first customer whether external verification of standing orders is needed |
| L22-4 | Root validity and ceremony at customer sites A and B | Root ceremony by the customer's administrator with INIDIN's runbook; check against Catenarch's ceremony records |
