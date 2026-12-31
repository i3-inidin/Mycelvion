# K18 Keys, package and operations: low-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.30 (K17 starts before the other holders of personal data after a restore, 6.2; draft 0.29: the readiness check says what to do, and in which step of the guide, 5.5; draft 0.28: a guardian of K20 reaches the tool that it guards, 6.3; draft 0.27: after a restore every unit whose database was put back is started again, 6.2; draft 0.26: units wait at their start, and programs that have to be started again, 5.1 and 5.6; how a unit says that it can do its work, 5.6; files that another unit gives out, 5.1; programs that are called with gRPC, and programs with a database, 5.1; whether a hold keeps the ring of an external party, 4.8; who uses `k18.secret`, 3; programs with consumers in other components, 5.1; OpenBao as key store, 4.4; whom a legal hold concerns, how far a certificate is and what is signed, versions that nobody needs any more, and no destruction during a halt, 4.3 and 4.8; key `k18.data`, 3; what the section of a journal says, how long it stays, and what stops when K13 does not take it, 4.3 and 4.6; rotation of wrapping keys and of the edge key, and how fast a halted key is replaced, 4.7; how the readiness check looks at an installation, its results and its report, 5.5; several units of one program, programs that people start, 5.1; calls of programs that are not ours, 5.1; order of all checks, and what needs the person of a ring, 4.3; health and purposes without a key of their own, 4.4 and 4.11; keys belong to the installation or to a person, not to an area, 2; key rules as a contract file, 3 and 4.3; what goes on during a halt, 4.3; takeover of the journal, 4.6; a halted key, 4.7; a ring after its destruction, 4.8; calls of programs that are not ours and checks of their files, 5.1; Ed25519 signs a short statement instead of a hash, 4.2; a replaced version signs five minutes longer for callers that name it, 4.7; consumers of the contract; part 3 secrets and key `k18.secret`, ADR-0038; NATS JetStream in the package 5.1, ADR-0036; threat table names the K18-D7 exception, 7; path-pinned egress for domain-bound agent keys, G-51; egress of `k01-front`, `k01-voice` and the K20 code routes, 6.3; readiness item R-15 for feature switches; readiness check 5.5 and installation guide; legal hold in 4.8, ring creation by K12 in 4.5) |
| **HLD** | [hld.md](hld.md) |
| **Part 2** | [lld-features.md](lld-features.md): operator feature switches (ADR-0028) |
| **Part 3** | [lld-secrets.md](lld-secrets.md): secrets held by components (ADR-0038) |
| **Contracts** | [`k18-key-service.openapi.yaml`](../../../contracts/k18-key-service.openapi.yaml), [`k18-key-rules.yaml`](../../../contracts/k18-key-rules.yaml), [`k18-events.asyncapi.yaml`](../../../contracts/k18-events.asyncapi.yaml), [`k18-errors.yaml`](../../../contracts/k18-errors.yaml), [`k18-installation.schema.yaml`](../../../contracts/k18-installation.schema.yaml), [`k18-readiness.schema.yaml`](../../../contracts/k18-readiness.schema.yaml), [`k18-unit-health.openapi.yaml`](../../../contracts/k18-unit-health.openapi.yaml), [`common.yaml`](../../../contracts/common.yaml) |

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
| Facade `k18-keys` | Single interface to keys; key rules; journal; JWKS | Rust, `hyper`, `rustls`; cryptography via `aws-lc-rs` |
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
| **Key** | `ref` (`<purpose>/<name>@<version>`), `purpose`, `algorithm`, `store` (adapter and ID in the store), `state` (active, verify_only, locked, destroyed), `created`, `rotation_due`, `ring` (optional) | No key material. Material lives only in the store. |
| **Key rule** | `purpose`, `algorithms`, who may sign, wrap, unwrap, create, rotate and destroy, kind of ring, `user_bound`, rotation, rate, what goes on during a halt | [`k18-key-rules.yaml`](../../../contracts/k18-key-rules.yaml); changed only by update or signed rule document (4.3). |
| **Ring** | `id`, `holder` (pseudonym), for `k13.person` also year and retention class, `state` | Groups keys that are destroyed together (analysis 9.5). |
| **Journal entry** | `sequence`, `previous`, `time`, `caller`, `subject` (pseudonym), `run`, `operation`, `keys`, `inputs` (for each key the hash given, or the SHA-256 of μ or of the statement), `outputs` (hashes of the signatures), `result` (requested, ok, denied, halted), `reason`, `hash` | Never plaintext or key material. |
| **Journal section** | `instance`, `from`, `to`, `last_hash`, `signature`, `evidence` (the entry in K13) | What K13 takes over (4.6). |
| **Destruction certificate** | `id`, `key` or `ring`, `versions`, `reason`, `request`, `state` (requested, executed, complete), `requested`, `executed`, `backup_free_from`, `grade` (N1 signed by the store, N2 attested by the facade), `store_proof` (if any), `signature`, `evidence` | K13 has an entry with its ID, K17 gets it as an event. |
| **Destruction list** | References of all destroyed keys and rings with certificate | Also stored in K13; reapplied after every restore (6.2). |

**Keys and areas (I-15).** A key belongs to the installation or, in a ring, to one person, who can have several areas. K18 is not told of an area, because a component calls it without a token. A component keeps areas apart with data keys: it has a data key of its own for each area or for smaller groups and names the area in the `context`, so that a data key opens only where it belongs.

---

## 3. Key catalogue

Every key has a fixed purpose. A purpose belongs to exactly one component. The table is the overview; what the facade enforces is [`k18-key-rules.yaml`](../../../contracts/k18-key-rules.yaml) (4.3). The facade creates the keys of the catalogue itself. Only rings, `k01.edge-tls` and `k02.external-token` exist when their component has created them.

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
| `k18.secret` | `k18-secrets` (credentials that components hold, and why people change them, part 3) | wrap, unwrap | AES-256-GCM | 365 days | Until the last value sealed with it is gone; reasons stay for the life of the installation |
| `k18.data` | K18.O (reasons and warnings of the feature switches, part 2) | wrap, unwrap | AES-256-GCM | 365 days | Until the last value sealed with it is gone; reasons stay for the life of the installation |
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
| Create key | `POST /v1/keys` | New ring, or the key of a purpose that exists only on request (3) |
| Rotate key | `POST /v1/keys/{ref}/rotate` | The version after the named one. Only K01 does this, for a new certificate of its edge (4.7) |
| Destroy | `POST /v1/destructions` | Request; the result is a destruction certificate |
| Get certificate | `GET /v1/destructions/{id}` | Destruction certificate |
| Verification keys | `GET /v1/jwks/{purpose}` and `/.well-known/jwks.json` | Public keys of all versions in `active` and `verify_only`. Keys of a ring only for whoever names the ring, so that nobody gets a list of people |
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
  F->>J: Write entry "ok" with signature hash durably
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
3. If `user_bound`, to sign, to unwrap and to create the ring: the call carries the person's access token (audience `k18`), forwarded by the calling component, and its `sub` is the ring's holder (4.5). For `k02.order` its `auth_time` is at most 5 minutes old. The facade verifies the token with its own keys of `k02.access-token` and asks K02 only for the list of revocations. Wrapping opens nothing and needs no person.
4. No halt from K14 for the call or the installation, and a current state of K14.
5. K13 has taken over the journal up to 15 minutes ago (4.6), unless the purpose goes on without that.
6. Rate within `max_per_second`, counted per component and instance.
7. The key exists, no halt names it, and its state allows the use (4.7).
8. The key store has proven that it serves the purpose (4.11).

The journal has the reason of every refusal, except too many uses (6), which would fill it. If the reason cannot be written, the answer is `k18.halted.journal`.

**During a halt** a purpose goes on only if it is needed to see, to prove or to end the halt (K14 LLD 3.9). The key rules say so with `continues: [halt]`: tokens and data of K02, checkpoints and personal parts of K13, releases of K14 and the TLS endpoint of K01. The same purposes work before K14 has given its first state, because K13, K02 and K14 need them to start. A halt of the key itself stops them too. **Nothing is destroyed** during a halt or while K13 has not taken over the journal in time (4.6), whatever the rule says: nothing waits for a destruction, and nobody can undo one. Halts with the effect `read_only` stop crossing 3 and not the facade.

**Start without a cycle.** K18 needs from the rest of the platform only its own K22 certificate and the K22 trust bundle. K02 needs K18 to sign tokens, and K13 needs K18 for checkpoints, but K18 needs neither of them to answer: component calls are decided by certificate, and only person-bound rings need a K02 token, which K02 can issue once K18 runs. The start order is K22, K18, K13, K02.

The key rules are part of the image of the facade, so the signature of the image covers them. An installation gets other rules only as a document of the same form that INIDIN OÜ has signed (`SignatureSet`); the facade verifies it at start-up and does not start with one that fails. Denials follow the catalogue's error model: to the outside only the class, the reason in the journal.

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

For development and tests there is a `store-test` adapter with keys in memory, and in a file of the unit's state directory so that a restart finds them. The facade starts with it only if the `development` profile is set; in every other profile it refuses to start.

**OpenBao** works through its Transit engine:

- **Keys:** every version of a key is a Transit key of its own, because Transit deletes only whole keys and K18 destroys single versions. Its name is the reference with `_` instead of `/` and `@`, e.g. `k13.checkpoint_classical_1`. It cannot be exported or backed up in clear text. When a key with this name exists already, the facade uses it only if it is of the ordered kind.
- **Signatures:** Transit gets the hash for ES256, the representative μ for ML-DSA-65 (`hash_algorithm: mldsa-mu`) and the statement for Ed25519 (4.2), and never a content.
- **Connection:** the TLS of the installation. The certificate of the other side must carry the name `k18-store`; a companion or the listener of OpenBao itself can present it.
- **Rights:** the facade signs in with a token from a file and renews it when half of its time is over. The policy of the token ([`policy.hcl`](../../../services/k18-keys/src/adapters/openbao/policy.hcl)) allows to create, use and destroy keys. It does not allow `create` for `encrypt`, because Transit would otherwise make a missing key by itself.
- **Failures:** OpenBao is away, sealed, refuses the token or does not have a key: `k18.halted.store` (4.10). Only a wrapped data key that does not open is a mistake of the caller.
- **One store at a time.** The facade does not move keys from one store to another.

**Health** (`GET /v1/health`) is `halted` while the journal cannot be written, the key store does not answer, no key of it has worked yet or K13 is too far behind (4.6), and `degraded` while it does not serve every purpose. The answer names those purposes; the reasons are in the log. A halt of K14 changes nothing here, because K14 asks for the health to find out whether keys can be used.

### 4.5 Keys per user (I-13)

- Every user with a personal store gets a ring `k12.user/<pseudonym>`. K02 creates the pseudonym; the facade knows no names. **K12 creates the ring** (`POST /v1/keys`, purpose `k12.user`) on the person's first write to the personal store, with the person's token (`sub` = that person); a second create for the same person returns the existing ring (`409`; its identifier is known), so concurrent first writes are safe.
- Unwrapping a data key from this ring is allowed only if **(a)** the calling component is K12, also when it works for an agent of the user, **and (b)** the access token names exactly this user as `sub`. An administrator role never replaces this.
- An agent acting for the user carries the user's `sub` and itself as `act`; that satisfies (b) if the delegation covers the personal store (checked by K03 before the call; the facade checks only `sub`).
- **Residual risk:** whoever administers the key store itself could use it without the facade. Countermeasures: store access separated from platform operations; store access logs are taken into the journal where the store supports it; HSM on request. The residual risk is stated in the customer documentation and in the [threat model for privileged administrators](../../operations/threat-model-administrators.md) (T-03).

### 4.6 Journal and evidence chain

- Every facade instance keeps its own hash chain in the journal (sequence number, previous hash). It holds the chain with a lock of the database that ends with its connection; an instance that starts goes on with the first chain that nobody holds.
- Every 1,000 entries or every minute, the facade signs a section with `k18.journal` (`SignatureSet`, 4.11): the chain, its first and its last entry, and the hash of the last one, which stands for all entries before it. These signatures have no entries of their own; the section is their proof.
- Before it signs, the facade follows the entries from the end of the last section. It never hands over a chain that is not what was written. Then nothing after that place gets into K13, and the facade halts like without K13.
- The facade writes every section as an entry `k18.journal.section` into K13 and repeats it with the same key until K13 has confirmed it. Only then may the facade remove journal entries older than 30 days, section by section and together with the signature. The last section of a chain stays, because the chain goes on after it. K13 keeps all sections.
- One instance at a time keeps house for all: it makes and hands over the sections of every chain, rotates keys and finishes destructions. A lock in the database says which one it is.
- **Mutual dependency with K13:** K13 signs its checkpoints via the facade. These signatures appear in the journal like any other use. K13 includes them in the *next* checkpoint. This avoids a loop.
- If K13 is unreachable for more than 15 minutes, the facade halts (except for `k13.checkpoint`, so K13 can start again). That is I-03. What counts is the age of the oldest entry that K13 has not taken over; every instance reads it every 5 seconds, and one that does not know it yet halts. K13 needs no key of K18 to take over a section, so both get out of this by themselves.

### 4.7 Rotation and verification keys

- Rotation runs automatically per the catalogue in section 3. The new version is published in the JWKS first (as `verify_only`) and used for signing only after a lead time of 1 hour, so verifiers know it. A new wrapping key works at once, because only the facade uses it.
- For five minutes after the switch the facade still signs with the replaced version for a caller that names it: callers read the JWKS at most that late, and the version stays verifiable anyway.
- Old versions move to `verify_only`. Verification keys for permanently verifiable purposes are also stored in K13, so proofs stay verifiable even after the store is replaced.
- **`k01.edge-tls`** is rotated only when K01 asks for it, because K01 binds every version to a certificate. The new version signs at once, first of all the request for its certificate, and the version before it goes on signing for K01 until K01 has changed over.
- On suspected compromise: emergency rotation via K14, by a halt of the key. The facade refuses the key at once, sets it to `locked` and tells K19 and K02 by an event. A **signing key** stays locked when the halt has ended: it leaves the JWKS, so open tokens become invalid, and a new version signs without lead time. A **wrapping key** opens its data again when the halt has ended, because the data would be lost otherwise; new data goes to a new version. The instance that keeps house (4.6) looks for halted keys every 5 seconds, and every 30 seconds after a failure. A locked version that was still waiting for its time leaves that time to the next one.

### 4.8 Destruction with proof (O-04)

```mermaid
sequenceDiagram
  participant A as Requester (K17 or K12)
  participant F as K18.S facade
  participant S as Key store
  participant K13 as K13
  A->>F: destroy(ring or key, reason, request)
  F->>F: Check rule (K17 for all rings, K12 and K13 for their own)
  F->>F: End of data: no active K17 legal hold for this holder (K17 LLD 3.1)
  F->>F: Entry in destruction list (state "requested")
  F->>S: destroy (per version, for rings all keys)
  S-->>F: Confirmation, possibly signed certificate (Sigillarch)
  F->>F: backup_free_from = max(store value, oldest expiry of a backup containing this key)
  F->>F: Build and sign destruction certificate (k18.journal)
  F->>K13: Entry k18.key.destroyed with the certificate's ID
  F-->>A: Destruction certificate
```

- **Rings only:** the operation destroys the ring of a person, or one version of its key after a compromise. Keys of the installation end by rotation: a version that no longer has to verify or open anything is destroyed by the facade itself.
- **Versions that nobody needs:** when the time in which a replaced version still verifies is over (`keep_days` of its rule), the instance that keeps house (4.6) destroys it in the same way, with the reason `replacement`, a certificate and an entry in K13. Purposes without such a time keep their versions.
- **Legal hold:** before destroying a ring for `data_subject_erasure` or `retention_end`, the facade asks K17 for active holds on the person (`GET /v1/legal-holds?pseudonym=`). It also asks when the ring is that of an external party; the answer is empty then, because no hold can name one (K17 LLD 3.1). A hold names the components that have to keep the data of the person, and a ring counts as data of the component in its purpose, e.g. `k12.user` of K12. When a hold names this component, the destruction is refused (`k18.conflict.legal_hold`, 409). Without an answer of K17 nothing is destroyed (`k18.halted.provider`, 503). Destructions for `compromise` or `replacement` are never held.
- **How far it is:** `requested` means that the versions are locked, so nobody can use them any more. `executed` means that the store has destroyed them, and `complete` that no backup has them either. The facade signs the canonical JSON of the certificate with both keys of `k18.journal` once the store has confirmed; state, signature and the entry in K13 are not part of what is signed.
- **A repeat** with the same request and the same ring or key returns the same certificate as it is by then, and destroys nothing more.
- **After a compromise** the key itself is usually halted. That does not stop its destruction.
- **Grade N1:** the store delivers its own signed certificate (Sigillarch). It is included unchanged.
- **Grade N2:** the store only confirms (OpenBao, PKCS#11). The facade attests the destruction with its own signature.
- **Key Vault:** the key is deleted and, if purge protection allows it, purged immediately. Otherwise `backup_free_from` names the end of the retention period. Until then the key is locked in the facade. Whether this is equivalent for the customer is clarified with the first customer at site A (L18-2).
- A certificate is never reported as "complete" while `backup_free_from` lies in the future. K17 shows both times.
- **If the store does not answer**, the certificate stays "requested", the ring is locked from that moment on, and the facade tries again until the store has confirmed. The same holds for the signature and for the entry in K13. A minute after the request the instance that keeps house takes over whatever is not finished.
- **After its destruction** a ring can be created again, for example when the evidence chain has to name the person once more. Until then a call that names no version learns that there is no such ring (`k18.invalid.not_found`), so its component knows that it has to create one. It starts with a new version; nothing that was wrapped before opens again, and a new erasure needs a new request.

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
| No current state of K14 | As during a halt (4.3): `k18.halted.halt_state` (503). |
| Caller not authorised | `k18.forbidden.rule` (403). Reason only in the journal. |
| User-bound, `sub` does not match | `k18.forbidden.rule` (403), same answer as above. |
| Key locked or destroyed | `k18.forbidden.state` (403). |
| Rate exceeded | `k18.halted.rate` (429, retryable). |
| Ring exists already; legal hold | `k18.conflict.exists` and `k18.conflict.legal_hold` (409). |
| K17 does not say whether there is a legal hold | `k18.halted.provider` (503). Nothing is destroyed. |
| Adapter reports a capability, probe fails | Capability counts as absent. The purposes that need it are reported as degraded and answer `k18.halted.store`; all others work. |

### 4.11 Post-quantum signatures

- **Dual signatures:** for purposes marked "A **and** B" the facade signs the hash (ES256) or the statement (Ed25519) with the classical key and the external μ with the ML-DSA key, writes one journal entry for both and returns both. Callers deliver them as a JWS JSON serialization with two signatures (`SignatureSet` in `common.yaml`). Verifiers require **both**; a signature set with only one is invalid.
- **Store without ML-DSA (K18-D7):** the facade generates the ML-DSA key with `aws-lc-rs`, stores it only wrapped by an AES-256 key of the store (`k18.pq-wrap`), unwraps it into locked memory for at most 5 minutes, and zeroises it afterwards. The classical part of a dual signature stays in the store, so a forger needs both. For ML-DSA-only purposes (tokens, workload CA) this key is the only one; customers who require hardware protection for them choose a store with ML-DSA (OpenBao 2.7 or later, Sigillarch, an HSM with ML-DSA). The capability report names the source of each signature.
- **Probe:** at start-up the facade signs and verifies a test vector per purpose and algorithm, or wraps and unwraps a data key; a purpose whose algorithms cannot be served is reported as degraded and refused, never downgraded to classical-only. It gets another chance every 30 seconds. A purpose whose keys exist only later (rings, keys on request) is served as soon as its algorithm has worked for another purpose.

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
  key-rules.json              only to replace the key rules of the release (4.3), signed
  feature-catalogue.yaml      switchable features and hard limits (part 2), signed
  network.yaml                allowed connections (6.3), made from the descriptions of the units
```

- Each unit describes in its `unit.json` ([`k18.unit.v1`](../../../contracts/k18-unit.schema.yaml), ADR-0043) which contracts it provides and calls, which events it publishes and follows, whether it has a database, what it reaches outside, and who comes in from outside; the last is true only of units of K01. Several units provide the same contract only if each of them says that it is one of several, such as the connectors of K09; whoever calls it gets the address of each. Allowed connections, event rights and addresses are made from these descriptions and the contracts; nobody writes them a second time. A program that runs as several units has one description for each, `unit.<part>.json` beside the first; they have the database and the configuration in common. Units of one component with programs of their own can work with one database as well, as the two of K09 do; one of them has it, the other names that one. A program that people start themselves, such as the verifier of K13, says so, and no installation runs it. The same holds for a set of files that another unit gives out, such as the web application of K01, which runs in the browsers of people: it names that unit, and its files are in the image of that unit.
- **Programs that are not ours**, such as a search engine, an object store or text extraction, have a description as well: image, user, port, and what they may write to. Most of them know no certificates with ML-DSA, so none is in the network of the components itself. The unit `k18-companion` stands before each of them (L18-6): it has the certificate of the program, e.g. `k09-search`, lets in only the units that use it, bounds their requests, records everyone else in K13, and reaches the program over a way that no other unit has. It tells the program in the header `Mycelvion-Caller` who calls. A program is asked over HTTP, and one that speaks gRPC, such as the engine of K07, over HTTP/2 with the outcome of each call. Files such as the configuration of a program lie beside its description, which also names the commands of the image that check them, e.g. the tests of alert rules: a program does not start with files that it does not accept. A program that every unit uses, the collector of K15, says so in its description, and every unit gets its address. A program that people open through another component, such as the dashboards of K15 through K01, names that component as a consumer; otherwise only units of its own component may use it. PostgreSQL and NATS need no companion; their TLS stacks verify ML-DSA certificates.
- **Calls of such a program**, for example of the collector to the stores of K15, go through its companion as well. The program asks it for `/<workload>/<path>` at an address that leads only from the program to the companion, and the companion passes the call on with the certificate of the program. It does so only for the workloads named for the program; every other wish is refused and recorded like a stranger at the entrance. The companion sets the call context, because the program knows none: the purpose `system.program-call`, a run, a trace and a deadline. The limits are those of the requests to the program, counted for themselves.
- **The database of such a program**, for example of the engine of K07, is a database of the installation like any other: one database and one role for the program, a certificate and a password for every connection. The program gets neither of them. It asks its companion, which signs in at the server and then passes the connection on. A program that wants several databases gets a schema for each in the one it has. Its description can name an image and commands that make and renew its tables; whoever runs the program runs them before every start, in the place of the program.
- **A program that ends by itself** although nothing in it is broken, such as the engine of K07 when its database is not there yet, says so in its description, with the reason. Whoever runs it starts it again whenever it ends, and reports every such start. For every other program, and for every unit of ours, an end is a fault that has to be seen: nobody hides it by starting them again.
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

A person starts `mycelvion-installer readiness`. It goes through the items of the [installation guide](../../operations/installation.md) and says for each one whether something is missing, where, and why. It repairs nothing, changes no configuration and does not know what runs the units: it asks the units, the database and the event transport over their contracts.

- **Results.** `pass`: everything that belongs to the item was seen and is right. `fail`: something is wrong or missing. `unknown`: nothing wrong was seen, but not everything could be looked at. The worst finding is the result of an item, the worst item that of the report. What the check cannot see never counts as passed.
- **Report.** Every item with its findings, in plain words and with the exact cause: as text for people and as a document ([`k18.readiness.v1`](../../../contracts/k18-readiness.schema.yaml)).
- **Where the installation answers** is in a document that whoever runs the units makes from their descriptions (5.1): [`k18.installation.v1`](../../../contracts/k18-installation.schema.yaml). They also open the way to all units for the time of the check; no unit has such a way (6.3).
- **Identity.** The program has a certificate of its own with the name `k18-installer` (K22 LLD 3), and no other rights: no access token, no purpose in the key service, no user of the database or of the event transport.
- **What to do.** An item that has not passed says what somebody has to do, and in which steps of the guide. CI compares the items and their steps with the guide, so no step by hand is left out of the report.
- **People** confirm what no program sees: R-12 to R-14, R-17 and R-18. What they say about it is in the report; the evidence chain gets only the numbers of these items.
- **Evidence.** Two entries `k18.readiness` in one run. The first one comes before everything else and shows that K13 takes entries; the second one has the results and the hash of the report. When K13 does not take one of them, `chain` fails and the report says so.
- **When.** After the installation, after every change at the IdP or in Microsoft 365, and before each update of an installation in the channel `fast`.

| Item | What the check looks at |
|---|---|
| R-01 | Every address of every unit: the unit proves its name with a valid certificate, and it is ready (5.6) |
| R-02 | K18 serves all purposes. The signatures of a checkpoint made during the check are valid, so the key store has just signed |
| R-03 | The database proves its name and lets nobody in without a password; the object storage can be written |
| R-04 | The public address shows a certificate for its name from an authority that counts for this installation, valid for at least 30 more days |
| R-06 | The checkpoint with the last time stamp. The stamp must be valid with one of the certificates that the person has taken from the trusted list of the EU |
| R-08, R-09 | What K02 says about its connection to the IdP and about the groups there |
| `chain` | The first entry of the check is in the tree of a new checkpoint with valid signatures; K13 signs without delay, and no gap in the time stamps is open |
| `events` | The event transport proves its name, and refuses a stranger as well as a certificate without rights there, such as the one of the check; every unit has the rights of its contracts and no others (5.1) |
| Others | What the guide says |

### 5.6 Health of a unit

Every unit answers one question of other components itself: can you do your work, since when, and if not, for whom do you wait ([`k18.unit-health.v1`](../../../contracts/k18-unit-health.openapi.yaml))? The frame of the units answers, so no component has code for it; for a program that is not ours, its companion does.

- **Ready** is a unit that has started and lacks nothing it needs: a current certificate and revocation list (K22), the halt state (K14), the cut-off list of tokens (K02), its database, and what its component adds. It looks at all of this every ten seconds and whenever somebody asks.
- **At its start** a unit waits for whom it needs, however long that takes. So the units can start in any order, also all at once after a loss of power, and nobody has to start one again because another came later. Only a refusal ends the start, such as a wrong certificate or a setting that is missing.
- **For whom it waits:** the name of each missing component and the code with which the unit answers its own callers meanwhile, no addresses and no texts of errors. A reason of its own, such as a program behind it that does not answer, names nobody. The whole reason is in the log of the unit and in the health report on its machine.
- **At any time:** a unit answers as soon as it has its certificate, also while it starts, during a halt and without the trust kernel, because then somebody wants to know. Until its component is there, everything else gets `unavailable.starting`; the callers report that to K15, not the unit.
- **Who may ask:** the readiness check (5.5) and K15. Everyone else gets `forbidden.edge`. That is in the log and raises an alert, but it is no entry in the evidence chain: the answer must not depend on K13.
- **K22** does not have the operation. Whoever has got a certificate has seen that it works.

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
  4. Whoever puts a database back **starts every unit that works with it again, all instances of each**. Most units that run on do not see that their database is an older one, and nothing in this section stops them. The table below names those that see it, and what they do about it. K18, K13 and K02 come first, because steps 1 to 3 need them. K17 comes next, before the other holders of personal data: they ask it at their start what they have to erase again, and one that takes the gate for that answers nobody before K17 has answered (K17 LLD 3.6). The start of the others counts as done when no instance from before is left: some become ready only after the halt, because they have to write into the chain (K13 LLD 6.1), and until then they answer nothing. The table below says what is missing without the start.
  5. K14 lifts the halt only after these four steps, with an observation phase.
- **What units do only at a start** (step 4):

  | Unit | Without a new start after its database was put back |
  |---|---|
  | `k05-assistant` | Conversations that were deleted can be read again (K05 LLD 3.2) |
  | `k09-ingest`, `k09-retrieval` | Documents that were deleted are found again (K09 LLD 3.4) |
  | `k19-token` | The ledger is not compared with the chain, so a token that was used can count as unused. Only the announcement `k18.restore` makes it begin a new epoch while it runs (K19 LLD 6) |
  | `k11-action` | If the backup is older than the last change of its rules, guardians get older rules than those by which K11 decides (K11 LLD 3.2) |
  | `k21-reports` | If the backup is older than the last change of its configuration, the rules of before count (K21 LLD 2.1) |
  | `k12-experience` | If the backup is older than the first record of an area in a year, an instance goes on with a hash key that the database does not have any more, and another one makes a new key |
  | `k18-keys` | If the backup is older than the last update, keys that came with it are missing: the unit creates only those of purposes that have not worked since its start |
  | `k13-acceptor` | The log is not compared with the last checkpoint, and no new epoch can begin (K13 LLD 4.1, 6.1) |
  | `k07-temporal` | The engine is a program that is not ours and has parts of its database in memory. What it does with an older one while it runs is not tested |
  | Every holder of personal data that uses `libs/go-privacy` (K01, K02, K05, K09, K12, K16, K21) | It notices within a minute that its database was put back, and erases again. If the backup or the standby is not even a minute old, it does not notice; what was erased for a person since can then be read until it asks K17 again, which it does every hour (K17 LLD 3.6) |
  | Every other unit with a database | If the backup is older than the last update, tables or columns are missing: a unit brings its database to its own version only when it starts |

  K03 and K18 (feature switches, secrets) also compare their databases with the chain every minute while they run. The nodes of K14 are never put back from a backup (K14 LLD), and a guardian begins with an empty database (K20 LLD 2.5).
- Restore is drilled quarterly per installation: by us for site C, for A and B with a tool the customer can run.

### 6.3 Network

- Default in every namespace: all traffic denied (NetworkPolicy). Only what is listed in `network.yaml` is allowed.
- Ingress from outside only to K01 (and to the JWKS endpoint for target systems and guardians).
- Egress to the outside only for: K09 (sources), K10 (model providers), K11 (targets, stage 2), K13 (time-stamping service), K02 (IDM), K01 `k01-front` (external agents on an area's allow-list, K01 LLD part 2, 5; the operator's customer app backend and the domains of domain-bound agent keys, part 2, 3.1; stage 3), K01 `k01-voice` (call control API of the telephony provider of each configured voice line, K01 LLD part 3, 2; stage 4), K20 (each guardian only the one tool that it guards, K20-D5, stage 2; the operator's smarthost and SMS provider for one-time codes, ADR-0030, stage 3), Flux (registry). Per target as a list of host names via an egress proxy. The `k01-front` list is generated from the allow-list entries and the operator's app backend, and the `k01-voice` list from the line's adapter; neither accepts a host from an agent or a requester. Fetches of domain-bound agent keys use a separate path-pinned rule of the egress proxy: `k01-front` may GET only `https://<domain>/.well-known/mycelvion-agent-keys.json` for a domain that K09 returned from the CRM for the conversation's reference, port 443, no redirects, at most 64 KiB (K01 LLD part 2, 3.1; G-51).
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
| L18-6 | ~~Do all TLS stacks in use verify ML-DSA certificates (rustls, Go `crypto/tls` including the NATS server, OpenSSL 3.5 for Python and Node.js)?~~ | Resolved: yes. `rustls`, Go and Node.js connect with each other in both roles ([pqc-compat](../../../tools/pqc-compat/README.md)); the NATS server and PostgreSQL do so with the units in every run of the platform (ADR-0043). Python follows with the first unit in it. A program that cannot gets a companion that terminates mTLS (`k18-companion`, 5.1), never a classical certificate |
| L18-7 | ML-DSA verification of JWS in every language | Rust `aws-lc-rs`, Go `crypto/mldsa` (Go 1.27); Python and TypeScript via one shared Rust library with bindings, decided by ADR before the first Python or TypeScript verifier |
| L18-4 | INIDIN OÜ registry: self-hosted or an EU provider's service? | Decide in the project before the first package ships |
| L18-5 | Health checks: own code or Flagger? | Start with Flux and readiness checks; add Flagger if load-based progressive delivery is needed |

---

## 10. Deviations

| Design | Code | Reason |
|---|---|---|
| The other items of the readiness check (5.5) | Only what people confirm (R-12 to R-14, R-17, R-18), and for every item what to do; everything else is `unknown` | Not built yet |
