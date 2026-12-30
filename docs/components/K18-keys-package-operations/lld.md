# K18 Keys, package and operations: low-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.14 (programs with consumers in other components, 5.1; calls of programs that are not ours and checks of their files, 5.1; Ed25519 signs a short statement instead of a hash, 4.2; a replaced version signs five minutes longer for callers that name it, 4.7; consumers of the contract; part 3 secrets and key `k18.secret`, ADR-0038; NATS JetStream in the package 5.1, ADR-0036; threat table names the K18-D7 exception, 7; path-pinned egress for domain-bound agent keys, G-51; egress of `k01-front`, `k01-voice` and the K20 code routes, 6.3; readiness item R-15 for feature switches; readiness check 5.5 and installation guide; legal hold in 4.8, ring creation by K12 in 4.5) |
| **HLD** | [hld.md](hld.md) |
| **Part 2** | [lld-features.md](lld-features.md): operator feature switches (ADR-0028) |
| **Part 3** | [lld-secrets.md](lld-secrets.md): secrets held by components (ADR-0038) |
| **Contracts** | [`k18-key-service.openapi.yaml`](../../../contracts/k18-key-service.openapi.yaml), [`k18-events.asyncapi.yaml`](../../../contracts/k18-events.asyncapi.yaml), [`common.yaml`](../../../contracts/common.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  subgraph Installation
    K[Components K01 … K21] -- mTLS with K22 certificate --> F[K18.S facade<br/>Rust, ≥ 2 instances]
    F --> J[(Journal<br/>chained, durable)]
    J -. taken over .-> K13[K13 evidence chain]
    F --> A{Adapters}
    A --> S1[Sigillarch]
    A --> S2[OpenBao Transit]
    A --> S3[Azure Key Vault / Managed HSM]
    A --> S4[HSM via PKCS#11]
    F --> JW[JWKS endpoint]
  K22[K22 certificate authority] -.->|certificates, trust bundle| K
  K22 -.-> F
    FL[Flux] -->|verifies signatures, helm upgrade| K
    V[Velero + native backups] --> K
  end
  R[(INIDIN OÜ registry, EU)] --> FL
```

| Building block | Task | Technology |
|---|---|---|
| Facade `k18-keys` | Single interface to keys; key rules; journal; JWKS | Rust, `axum`, `rustls`; cryptography for verification via `aws-lc-rs` |
| Journal | Every use and change, chained, durably written before the response | Append-only PostgreSQL table (CloudNativePG), hash chain per instance |
| Adapters | Translation to the respective key store | One Rust module per store behind a shared interface (`trait KeyStore`) |
| Package | Helm chart, images, offline package | Helm 3, OCI registry, cosign, CycloneDX |
| Updates | Automatic and reversible | Flux (`OCIRepository` with cosign verification, `HelmRelease` with rollback) |
| Backup | Kubernetes objects and data stores | Velero, plus native backups per data store |

**Language (ADR-0001):** Rust for the facade for memory safety and cryptography, and because Sigillarch and Mnemosarch are written in Rust. Their connectors (`mn-sigillarch`, the Keyportis signer) can be adopted (ADR-0016). Package and operations consist of Helm, Kustomize and Flux; own code only for the update health checks (Go, for the Kubernetes libraries).

---

## 2. Data model

| Object | Fields | Note |
|---|---|---|
| **Key** | `ref` (`<purpose>/<name>@<version>`), `purpose`, `area`, `algorithm`, `store` (adapter and ID in the store), `state` (active, verify_only, locked, destroyed), `created`, `rotation_due`, `ring` (optional) | No key material. Material lives only in the store. |
| **Key rule** | `purpose`, `operations` (sign, wrap, unwrap, destroy), `allowed_callers` (component IDs), `user_bound` (yes/no), `max_rate`, `version`, `signature` | Part of the package; changed only by update or signed rule document. |
| **Ring** | `id`, `kind` (user, evidence_person), `holder` (pseudonym), `area`, `state` | Groups keys that are destroyed together (analysis 9.5). |
| **Journal entry** | `sequence`, `previous_hash`, `time`, `caller`, `sub` (pseudonym), `run`, `operation`, `key`, `input_hash` (the hash given, or the SHA-256 of μ or of the statement), `result` (ok, denied, halted), `hash` | Never plaintext or key material. |
| **Destruction certificate** | `id`, `key` or `ring`, `versions`, `requested`, `executed`, `backup_free_from`, `grade` (N1 signed by the store, N2 attested by the facade), `store_proof` (if any), `signature` | Sent as an event to K13 and K17. |
| **Destruction list** | References of all destroyed keys and rings with certificate | Also stored in K13; reapplied after every restore (6.2). |

---

## 3. Key catalogue

Every key has a fixed purpose. A purpose belongs to exactly one component.

| Purpose | Holder | Operation | Algorithm | Rotation | Keep verification key |
|---|---|---|---|---|---|
| `k02.access-token` | K02 | sign | ML-DSA-65 | 30 days | Maximum token lifetime + 1 day |
| `k02.external-token` | K02 (only created if an external system must verify a Mycelvion token; registered exception, guideline 7.6) | sign | ES256 | 30 days | Maximum token lifetime + 1 day |
| `k02.task-plan` | K02 (signed task plans, ADR-0020) | sign | ML-DSA-65 | 30 days | 1 year |
| `k02.order` | ring per person (K02 LLD part 2, 7): the person's half of the standing order signature | sign, **user-bound, fresh sign-in ≤ 5 min** | ML-DSA-65 | 365 days | Until destruction (orders stay verifiable through K13) |
| `k03.policy` | K03 (policy administration) | sign | Ed25519 **and** ML-DSA-65 | 365 days | Permanently |
| `k19.action-token` | K19 | sign | ML-DSA-65 | 30 days | Permanently (receipts stay verifiable) |
| `k11.receipt` | K11 | sign | ES256 **and** ML-DSA-65 | 30 days | Permanently |
| `k11.rule-document` | K11 (rule administration) | sign | Ed25519 **and** ML-DSA-65 | 365 days | Permanently |
| `k11.decision` | K11 (rulebook decisions for K19) | sign | ML-DSA-65 | 30 days | 1 year |
| `k14.release` | K14 (releases of halts) | sign | Ed25519 **and** ML-DSA-65 | 365 days | Permanently |
| `k17.proof` | K17 (proof packages) | sign | Ed25519 **and** ML-DSA-65 | 365 days | Permanently |
| `k04.package` | K04 (marketplace packages, stage 4) | sign | Ed25519 **and** ML-DSA-65 | 365 days | Permanently |
| `k13.checkpoint` | K13 | sign | Ed25519 **and** ML-DSA-65 | 90 days | Permanently |
| `k18.journal` | K18 | sign | Ed25519 **and** ML-DSA-65 | 90 days | Permanently |
| `k01.edge-tls` | K01 (TLS endpoints reached by browsers and external clients; registered exception) | sign | ES256 certificate from a public or the customer's CA; ML-DSA-65 as soon as clients accept it. Key exchange stays `X25519MLKEM768` first | per CA | Until the certificate has expired |
| `<component>.data` | per data store | wrap, unwrap | AES-256-GCM (KEK), data key per object group | 365 days, old material only for unwrapping | Until all data is rewrapped |
| `k12.user` | ring per user | wrap, unwrap, **user-bound** | AES-256-GCM | 365 days | Until destruction |
| `k13.person` | ring per person, year and retention class in the evidence chain (K13 LLD 2.3) | wrap, unwrap | AES-256-GCM | never (destruction only) | Until destruction |
| `k18.pq-wrap` | K18.S (ML-DSA keys of stores without ML-DSA, 4.11) | wrap, unwrap | AES-256-GCM | 365 days | Until all wrapped keys are destroyed |
| `k18.secret` | K18.S (secret values where no secret store is configured, part 3) | wrap, unwrap | AES-256-GCM | 365 days | Until the last secret version wrapped with it is destroyed |
| `k18.backup` | K18.O | wrap, unwrap | AES-256-GCM | 365 days | Until the last backup encrypted with it has expired |

Algorithms follow the coding guideline, chapter 7 (ADR-0018): "A **and** B" means two signatures by two keys of one purpose, delivered together (4.11); on a store without Ed25519 (Key Vault) the classical half is ES256. Classical-only purposes exist only where an external system is the verifier; they are registered exceptions and listed in the CBOM.

Images and charts are **not** signed in an installation but at INIDIN OÜ in the build pipeline (5.2).

---

## 4. Key service

### 4.1 Operations

Contract `k18.key-service.v1`. All operations except JWKS require the mandatory context from the interface catalogue (mTLS, purpose, run); a person's access token is needed only for user-bound rings (4.3).

| Operation | Path | Result |
|---|---|---|
| Sign | `POST /v1/sign` | Signature over a given hash, external μ or short statement (4.2); the facade never sees the content |
| Wrap | `POST /v1/wrap` | New data key, in plaintext for the caller and wrapped for storage; or wrapping of an existing one |
| Unwrap | `POST /v1/unwrap` | Plaintext of the data key; the caller keeps it in memory for at most 5 minutes |
| Create key | `POST /v1/keys` | New key or ring for a purpose from the catalogue |
| Rotate key | `POST /v1/keys/{ref}/rotate` | New version; the old version moves to `verify_only` |
| Destroy | `POST /v1/destructions` | Request; the result is a destruction certificate |
| Get certificate | `GET /v1/destructions/{id}` | Destruction certificate |
| Verification keys | `GET /v1/jwks/{purpose}` and `/.well-known/jwks.json` | Public keys of all versions in `active` and `verify_only` |
| Health | `GET /v1/health` | Ready, halted or degraded; per adapter |

### 4.2 Signing flow

```mermaid
sequenceDiagram
  participant C as Component (e.g. K19)
  participant F as K18.S facade
  participant J as Journal
  participant S as Key store
  C->>F: sign(purpose, hash, algorithm) with mTLS, access token, purpose, run
  F->>F: 1. context complete? 2. caller allowed by key rule? 3. halt from K14? 4. rate?
  F->>J: Write "requested" entry durably
  F->>S: Signature over hash
  S-->>F: Signature
  F->>J: Write "executed" entry with signature hash durably
  F-->>C: Signature, key ref with version
```

- The facade signs **only hashes** (SHA-256 or SHA-384). Building the content and the hash stays with the caller. For ML-DSA the caller sends the **external μ** of FIPS 204 (64 bytes, computed over the message with the key's public key from the JWKS) instead of a hash and names that key; the result is an ordinary ML-DSA signature over the message (4.11).
- **Ed25519 is the exception:** it signs the message itself (RFC 8032), and neither JWS nor the signed notes of K13 accept a form over a hash. The caller sends a **statement** of at most 4 KB that names what is signed by its hash, such as a checkpoint, a release of a halt, or the set, version and hash of a policy. Larger or confidential content never goes to the facade. The journal keeps the statement's SHA-256 only.
- No durably written entry, no signature (I-03; Sigillarch pattern 9.3, item 4).
- If the store fails, the answer is "halted", never a local fallback signature.

### 4.3 Key rules and caller checks

The facade checks in a fixed order and stops at the first failure:

1. mTLS certificate valid, chaining to the K22 trust bundle and not on its revocation list; component ID from the certificate. K18 decides by the certificate and needs no K02 token for this (I-23).
2. The key's purpose belongs to the component according to the key rule; the operation is allowed.
3. If `user_bound`: the call carries the person's access token (signature via K02's JWKS, audience `k18`), forwarded by the calling component, and its `sub` is the ring's holder (4.5). For `k02.order` its `auth_time` is at most 5 minutes old.
4. No halt from K14 for key, component or installation.
5. Rate within `max_rate`.

**Start without a cycle.** K18 needs from the rest of the platform only its own K22 certificate and the K22 trust bundle. K02 needs K18 to sign tokens, and K13 needs K18 for checkpoints, but K18 needs neither of them to answer: component calls are decided by certificate, and only person-bound rings need a K02 token, which K02 can issue once K18 runs. The start order is K22, K18, K13, K02.

The key rules are part of the package (file `key-rules.yaml` in the chart) and are verified against their signature at start-up. Denials follow the catalogue's error model: to the outside only the class, the reason in the journal.

### 4.4 Adapters and capabilities

Every adapter reports its capabilities at start-up. The facade measures them with a probe (Keyportis pattern: what is not proven counts as absent).

| Capability | Sigillarch | OpenBao Transit | Azure Key Vault / Managed HSM | HSM (PKCS#11) |
|---|---|---|---|---|
| Sign ES256, Ed25519 | yes | yes | ES256 yes; Ed25519 no | per device |
| Sign ML-DSA-65 | yes | yes, from OpenBao 2.7 (Transit `mldsa-65`) | no: facade signs with a store-wrapped key (4.11) | per device, otherwise as Key Vault |
| Wrap/unwrap (AES-256) | yes | yes | yes, Managed HSM only (AES-KW, AES-GCM); the standard vault, which wraps with RSA, is not supported | yes |
| Immediate destruction | yes, confirmed by all nodes | yes (`deletion_allowed`) | no: soft delete with 7 to 90 days retention, then final | yes (`C_DestroyObject`) |
| Signed destruction certificate from the store | **yes** (certificate with "backup-free from") | no | no | no |
| Destroy rings together | yes | no (facade destroys one by one) | no (facade destroys one by one) | per device |
| Runs as a container | no (dedicated VMs) | yes | Azure service | device or service |
| No cloud vendor lock-in | yes | yes | no | yes |

Default per deployment site and profile:

| Profile | Site | Default store | Alternative |
|---|---|---|---|
| `small` (k3s, one VM) | B, C | OpenBao in the cluster | Sigillarch on dedicated VMs |
| `standard` (Kubernetes, highly available) | A | Azure Key Vault Managed HSM | OpenBao in the cluster, if the customer does not want to bind to Azure (I-20) |
| `standard` | B | Customer's HSM | Sigillarch or OpenBao |
| `standard` | C | Sigillarch on dedicated VMs (operated by us) | OpenBao |

For development and tests there is a `store-test` adapter with keys in memory. The facade starts with it only if the `development` profile is set; in every other profile it refuses to start.

### 4.5 Keys per user (I-13)

- Every user with a personal store gets a ring `k12.user/<pseudonym>`. K02 creates the pseudonym; the facade knows no names. **K12 creates the ring** (`POST /v1/keys`, purpose `k12.user`) on the person's first write to the personal store, with the person's token (`sub` = that person); a second create for the same person returns the existing ring (`409` with its reference), so concurrent first writes are safe.
- Unwrapping a data key from this ring is allowed only if **(a)** the calling component is K12 (or an agent via K06 on behalf of the user) **and (b)** the access token names exactly this user as `sub`. An administrator role never replaces this.
- An agent acting for the user carries the user's `sub` and itself as `act`; that satisfies (b) if the delegation covers the personal store (checked by K03 before the call; the facade checks only `sub`).
- **Residual risk:** whoever administers the key store itself could use it without the facade. Countermeasures: store access separated from platform operations; store access logs are taken into the journal where the store supports it; HSM on request. The residual risk is stated in the customer documentation and in the [threat model for privileged administrators](../../operations/threat-model-administrators.md) (T-03).

### 4.6 Journal and evidence chain

- Every facade instance keeps its own hash chain in the journal (sequence number, previous hash). Every 1,000 entries or every minute, the facade signs a section with `k18.journal`.
- K13 takes over the sections via the `k18.journal.section` event and confirms them. Only then may the facade remove journal entries older than 30 days.
- **Mutual dependency with K13:** K13 signs its checkpoints via the facade. These signatures appear in the journal like any other use. K13 includes them in the *next* checkpoint. This avoids a loop.
- If K13 is unreachable for more than 15 minutes, the facade halts (except for `k13.checkpoint`, so K13 can start again). That is I-03.

### 4.7 Rotation and verification keys

- Rotation runs automatically per the catalogue in section 3. The new version is published in the JWKS first (as `verify_only`) and used for signing only after a lead time (default: 1 hour), so verifiers know it.
- For five minutes after the switch the facade still signs with the replaced version for a caller that names it: callers read the JWKS at most that late, and the version stays verifiable anyway.
- Old versions move to `verify_only`. Verification keys for permanently verifiable purposes are also stored in K13, so proofs stay verifiable even after the store is replaced.
- On suspected compromise: emergency rotation via K14 ("lock key"), state `locked`, event to K19 and K02 (open tokens become invalid).

### 4.8 Destruction with proof (O-04)

```mermaid
sequenceDiagram
  participant A as Requester (K17 or K12)
  participant F as K18.S facade
  participant S as Key store
  participant K13 as K13
  A->>F: destroy(ring or key, reason, request)
  F->>F: Check rule (only K17, K12 for own rings, K13 for k13.person)
  F->>F: Personal ring: no active K17 legal hold (K17 LLD 3.1)
  F->>F: Entry in destruction list (state "requested")
  F->>S: destroy (per version, for rings all keys)
  S-->>F: Confirmation, possibly signed certificate (Sigillarch)
  F->>F: backup_free_from = max(store value, oldest expiry of a backup containing this key)
  F->>F: Build and sign destruction certificate (k18.journal)
  F->>K13: Event k18.key.destroyed with certificate
  F-->>A: Destruction certificate
```

- **Legal hold:** before destroying a personal ring (`k12.user/<p>`, `k13.person/<p>/<year>/<class>`) for `data_subject_erasure` or `retention_end`, the facade asks K17 for active holds on the person (`GET /v1/legal-holds?pseudonym=`). An active hold refuses the destruction (`409`, reason `legal_hold`); if K17 cannot be reached, the facade refuses too. Destructions for `compromise` or `replacement` are never held.
- **Grade N1:** the store delivers its own signed certificate (Sigillarch). It is included unchanged.
- **Grade N2:** the store only confirms (OpenBao, PKCS#11). The facade attests the destruction with its own signature.
- **Key Vault:** the key is deleted and, if purge protection allows it, purged immediately. Otherwise `backup_free_from` names the end of the retention period. Until then the key is locked in the facade. Whether this is equivalent for the customer is clarified with the first customer at site A (L18-2).
- A certificate is never reported as "complete" while `backup_free_from` lies in the future. K17 shows both times.

### 4.9 Component certificates (from K22)

- Component certificates no longer come from K18. K22, the platform's certificate authority built from Catenarch (ADR-0021), issues each component a certificate with the ID `spiffe://<installation>/<component>`, ML-DSA-65 keys and signatures (RFC 9881), lifetime 24 hours, renewal after 16 hours. TLS between components uses `X25519MLKEM768` only (interface catalogue, section 3).
- K18 is a consumer of K22 like every other component; its CA keys are in K22's own key store, not in K18.S. This removes the cycle in which K18 issued the certificates it then checked.
- K18 still provides the package and operations around K22 (Helm chart, backup, updates).

### 4.10 Failure cases

| Case | Behaviour |
|---|---|
| Store unreachable | `k18.halted.store` (503, retryable). No fallback key. Event to K14 and K15. |
| Journal not writable | `k18.halted.journal` (503). No operation is executed. |
| K13 unreachable for more than 15 minutes | Halt except `k13.checkpoint` (4.6). |
| Caller not authorised | `k18.forbidden.rule` (403). Reason only in the journal. |
| User-bound, `sub` does not match | `k18.forbidden.rule` (403), same answer as above. |
| Key locked or destroyed | `k18.forbidden.state` (403). |
| Rate exceeded | `k18.halted.rate` (429, retryable). |
| Adapter reports a capability, probe fails | Capability counts as absent; start only if no mandatory purpose needs it. |

### 4.11 Post-quantum signatures

- **Dual signatures:** for purposes marked "A **and** B" the facade signs the hash (ES256) or the statement (Ed25519) with the classical key and the external μ with the ML-DSA key, writes one journal entry for both and returns both. Callers deliver them as a JWS JSON serialization with two signatures (`SignatureSet` in `common.yaml`). Verifiers require **both**; a signature set with only one is invalid.
- **Store without ML-DSA (K18-D7):** the facade generates the ML-DSA key with `aws-lc-rs`, stores it only wrapped by an AES-256 key of the store (`k18.pq-wrap`), unwraps it into locked memory for at most 5 minutes, and zeroises it afterwards. The classical part of a dual signature stays in the store, so a forger needs both. For ML-DSA-only purposes (tokens, workload CA) this key is the only one; customers who require hardware protection for them choose a store with ML-DSA (OpenBao 2.7 or later, Sigillarch, an HSM with ML-DSA). The capability report names the source of each signature.
- **Probe:** at start-up the facade signs and verifies a test vector per purpose and algorithm; a purpose whose algorithms cannot be served is reported as degraded and refused, never downgraded to classical-only.

---

## 5. Package

### 5.1 Structure

```
charts/mycelvion/
  Chart.yaml                  version = platform version
  values.yaml                 defaults
  profiles/
    small.yaml                k3s, one VM, one instance per service, OpenBao
    standard.yaml             Kubernetes, highly available, ≥ 2 instances
    development.yaml          store-test allowed, CI only
  sites/
    a-azure.yaml              Key Vault, Workload Identity, Azure Disk/Files
    b-datacentre.yaml         HSM or Sigillarch, customer storage classes
    c-inidin.yaml             Sigillarch, remote access for operation by us
  charts/                     sub-charts per component (k01 … k21) and per data store
  key-rules.yaml              key rules (4.3), signed
  feature-catalogue.yaml      switchable features and hard limits (part 2), signed
  network.yaml                allowed connections (6.3), made from the descriptions of the units
```

- Each unit describes in its `unit.json` ([`k18.unit.v1`](../../../contracts/k18-unit.schema.yaml), ADR-0043) which contracts it provides and calls, which events it publishes and follows, whether it has a database and what it reaches outside. Allowed connections, event rights and addresses are made from these descriptions and the contracts; nobody writes them a second time.
- **Programs that are not ours**, such as a search engine, an object store or text extraction, have a description as well: image, user, port, and what they may write to. Most of them know no certificates with ML-DSA, so none is in the network of the components itself. The unit `k18-companion` stands before each of them (L18-6): it has the certificate of the program, e.g. `k09-search`, lets in only the units that use it, bounds their requests, records everyone else in K13, and reaches the program over a way that no other unit has. It tells the program in the header `Mycelvion-Caller` who calls. Files such as the configuration of a program lie beside its description, which also names the commands of the image that check them, e.g. the tests of alert rules: a program does not start with files that it does not accept. A program that every unit uses, the collector of K15, says so in its description, and every unit gets its address. A program that people open through another component, such as the dashboards of K15 through K01, names that component as a consumer; otherwise only units of its own component may use it. PostgreSQL and NATS need no companion; their TLS stacks verify ML-DSA certificates.
- **Calls of such a program**, for example of the collector to the stores of K15, go through its companion as well. The program asks it for `/<workload>/<path>` at an address that leads only from the program to the companion, and the companion passes the call on with the certificate of the program. It does so only for the workloads named for the program; every other wish is refused and recorded like a stranger at the entrance. The companion sets the call context, because the program knows none: the purpose `system.program-call`, a run, a trace and a deadline. The limits are those of the requests to the program, counted for themselves.
- An installation is created from `values.yaml` + a profile + a site + the customer's values.
- Data stores run via operators (e.g. CloudNativePG for PostgreSQL). Which data store each component uses is set by the LLDs of K09, K12 and K13. K18 requires: containers, encryption with `<component>.data`, backup per 6.2.
- **Event transport (ADR-0036):** NATS with JetStream as a sub-chart; one server in `small`, three nodes with stream replication 3 in `standard`. mTLS only with K22 certificates (TLS 1.3, `X25519MLKEM768`); each SPIFFE ID maps to a NATS user that may publish only under `mycelvion.<kNN>.>` and subscribe only to the subjects its contracts consume. The readiness check verifies the mapping and that an unknown certificate is refused.

### 5.2 Build pipeline (at INIDIN OÜ)

1. Reproducible build per component; base images without a shell (distroless) where possible.
2. **SBOM** per image (CycloneDX) and provenance (SLSA provenance).
3. **Licence check** against the allow list from ADR-0011; a violation fails the build. Code adopted from our own projects is listed with origin and commit in `NOTICE` (ADR-0016).
4. Signing of images, chart, SBOM and provenance with cosign. The signing key lives in an HSM or Sigillarch at INIDIN OÜ, not in CI.
5. Storage in INIDIN OÜ's OCI registry in the EU. Customers can mirror into their own registry.

### 5.3 Offline package

A signed archive with chart, all images, SBOMs, signatures, the cosign verification key and verification instructions. For installations without internet; updates arrive the same way. Time stamps for K13 are then added later (ADR-0006).

### 5.4 Deployment site A: Azure

- **Variant A1:** offered as a Kubernetes application in Azure Marketplace on the customer's AKS. The deployment installs Flux and the chart with profile `standard` and site `a-azure`.
- **Variant A2:** for small customers, a template (Bicep) that creates a VM with k3s and installs the chart with profile `small`.
- Access to Key Vault via Workload Identity, without stored secrets.
- Whether we operate as a Managed Application or the customer operates themselves is a contractual question; the package supports both.


### 5.5 Readiness check

The installer command `mycelvion-installer readiness` checks the prerequisites of the [installation guide](../../operations/installation.md) (R-01 to R-11, R-15 feature review, evidence chain, question path) and reports pass or fail per item with the reason. It runs read-only with the installer's own enrolment, writes its report as `k18.readiness` to K13 (when K13 runs) and never changes configuration. Items a program cannot see (ceremony, works council) are confirmed by a person in the report. The check is re-run after every IdP or Microsoft 365 change and before each update of a `fast` channel installation.

---

## 6. Operations

### 6.1 Updates

| Step | Setting |
|---|---|
| Channels | `stable` (default, every 2 weeks) and `fast` (weekly); security fixes immediately in both |
| Source | Flux `OCIRepository` with cosign signature verification against INIDIN OÜ's verification key; unsigned charts are never applied |
| Before | Backup (6.2) and check that all contracts of the new version satisfy the n-1 rule |
| Databases | Only "expand, then contract": version n adds, version n+1 at the earliest removes. So n-1 keeps running on the new schema. |
| Rollout | Component by component; health checks: readiness, error rate, contract probes, no gap in the K13 chain |
| Rollback | Automatic by Flux if a health check fails for 10 minutes |
| Proof | Every update and rollback as a `k18.update.*` event in K13 |
| Customer controls | Maintenance window, channel, deferral up to 30 days (security fixes up to 7 days) |

### 6.2 Backup and restore

- Velero backs up the Kubernetes objects; each data store additionally backs up with its own method (e.g. CloudNativePG with continuous backup). All backups are encrypted with `k18.backup`.
- Default: daily full, continuous for databases, retention 30 days. Restore targets: data loss at most 15 minutes, duration at most 4 hours.
- The facade tracks for each key which backups still contain it. This yields `backup_free_from` (4.8).
- **After every restore**, before any crossing reopens:
  1. The facade reapplies the destruction list from K13. Keys destroyed after the backup are locked immediately and destroyed again (I-09).
  2. K19 revokes all open action tokens, K02 all access tokens (HLD K19).
  3. K13 checks the chain for gaps and records the restore.
  4. K14 lifts the halt only after these three steps, with an observation phase.
- Restore is drilled quarterly per installation: by us for site C, for A and B with a tool the customer can run.

### 6.3 Network

- Default in every namespace: all traffic denied (NetworkPolicy). Only what is listed in `network.yaml` is allowed.
- Ingress from outside only to K01 (and to the JWKS endpoint for target systems and guardians).
- Egress to the outside only for: K09 (sources), K10 (model providers), K11 (targets, stage 2), K13 (time-stamping service), K02 (IDM), K01 `k01-front` (external agents on an area's allow-list, K01 LLD part 2, 5; the operator's customer app backend and the domains of domain-bound agent keys, part 2, 3.1; stage 3), K01 `k01-voice` (call control API of the telephony provider of each configured voice line, K01 LLD part 3, 2; stage 4), K20 (the operator's smarthost and SMS provider for one-time codes, ADR-0030; stage 3), Flux (registry). Per target as a list of host names via an egress proxy. The `k01-front` list is generated from the allow-list entries and the operator's app backend, and the `k01-voice` list from the line's adapter; neither accepts a host from an agent or a requester. Fetches of domain-bound agent keys use a separate path-pinned rule of the egress proxy: `k01-front` may GET only `https://<domain>/.well-known/mycelvion-agent-keys.json` for a domain that K09 returned from the CRM for the conversation's reference, port 443, no redirects, at most 64 KiB (K01 LLD part 2, 3.1; G-51).
- Internally: only mTLS with K22 certificates (4.9).

### 6.4 Observability

- OpenTelemetry Collector as part of the package; tracing, metrics and logs of all components.
- Logs contain no content and no real names; people only as pseudonyms. Evaluation per person is excluded (I-12); K15 aggregates.
- K18 metrics: signatures per purpose, facade latency (target: 95th percentile ≤ 20 ms excluding store latency), error rate per adapter, age of the oldest pending journal takeover, days until the next rotation per key.

### 6.5 Access by us

- For site A (if we operate) and C: access only on request, time-limited (default 4 hours), approved by the customer and recorded as an event in K13. No permanent access.
- Even then there is no access to content and the personal store (I-13, 4.5).

---

## 7. Security

| Threat | Countermeasure |
|---|---|
| A component misuses another's key | Key rules per purpose and component; mTLS ID; journal |
| Theft of a private key | Keys never leave the store, except ML-DSA keys of a store without ML-DSA, which are unwrapped into locked memory for at most 5 minutes (K18-D7, 4.11); otherwise the facade sees only hashes; emergency rotation via K14 |
| Forged update | cosign verification by Flux; INIDIN OÜ verification key in the package and published separately |
| Administrator reads the personal store | User-bound rings (4.5); residual risk documented |
| Restore brings back deleted data | Destruction list reapplied after every restore (6.2) |
| Supply chain (dependencies) | SBOM, licence and vulnerability checks in CI, provenance |
| Lateral movement in the cluster | Network denied by default, only mTLS, egress only via proxy |
| Quantum computer forges signatures or decrypts traffic | ML-DSA-65 for tokens and certificates, dual signatures for every long-lived proof, `X25519MLKEM768` for TLS, AES-256 only (4.11, guideline 7); algorithm stated in every signature |

---

## 8. Tests

| Kind | Content |
|---|---|
| Contract tests | `k18.key-service.v1` against every adapter combination, with the same cases |
| Adapter tests | Sigillarch and OpenBao as containers in CI; Key Vault against an Azure test environment (nightly); PKCS#11 against SoftHSM |
| Properties | No signature without a journal entry; user-bound rings never without a matching `sub`; `k02.order` never without a sign-in at most 5 minutes old; hash chain without gaps |
| Trust | Callers decided by K22 certificate alone; revoked or foreign certificate refused; cold start in the order K22, K18, K13, K02 without any token |
| Failure | Switch off store, journal and K13 one at a time; expected: halt, no fallback key |
| Updates | Each version: installation n-1 → n → rollback → n on k3s and AKS in CI |
| Restore | Backup, destroy a ring, restore; expected: ring stays destroyed |
| Package | Signatures, SBOM and licences are verified in CI as a customer would |
| Performance | 2,000 signatures per second per facade instance with OpenBao (target; to be measured) |

---

## 9. Open points

| No. | Question | Proposal |
|---|---|---|
| L18-1 | Sigillarch as a container for k3s? | OpenBao for `small` for now; clarify a Sigillarch container package with the Sigillarch project |
| L18-2 | Is Key Vault's deletion proof (7 to 90 days retention) equivalent for customers? | Shortest retention (7 days) as default; clarify with the first customer at site A |
| L18-3 | ~~Can OpenBao and Key Vault sign with ML-DSA-65?~~ | Resolved: OpenBao from 2.7 yes; Key Vault no, covered by K18-D7 (4.11) |
| L18-6 | Do all TLS stacks in use verify ML-DSA certificates (rustls, Go `crypto/tls` including the NATS server, OpenSSL 3.5 for Python and Node.js)? | Test in the first build; a stack that cannot gets a companion that terminates mTLS (`k18-companion`, 5.1), never a classical certificate |
| L18-7 | ML-DSA verification of JWS in every language | Rust `aws-lc-rs`, Go `crypto/mldsa` (Go 1.27); Python and TypeScript via one shared Rust library with bindings, decided by ADR before the first Python or TypeScript verifier |
| L18-4 | INIDIN OÜ registry: self-hosted or an EU provider's service? | Decide in the project before the first package ships |
| L18-5 | Health checks: own code or Flagger? | Start with Flux and readiness checks; add Flagger if load-based progressive delivery is needed |
