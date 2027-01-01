# K18 Keys, package and operations: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Part 2** | [lld-features.md](lld-features.md): operator feature switches (ADR-0028) |
| **Part 3** | [lld-secrets.md](lld-secrets.md): secrets held by components (ADR-0038) |
| **Part 4** | [lld-operations.md](lld-operations.md): package and operations, sections 5 and 6 |
| **Part 5** | [lld-preparation.md](lld-preparation.md): what an installation needs before its units start |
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
| **Key rule** | `purpose`, `algorithms`, who may sign, wrap, unwrap, create, rotate and destroy, kind of ring, `user_bound`, rotation, rate, what goes on during a halt, whether K18 confirms signatures after a lock | [`k18-key-rules.yaml`](../../../contracts/k18-key-rules.yaml); changed only by update or signed rule document (4.3). |
| **Ring** | `id`, `holder` (pseudonym), for `k13.person` also year and retention class, `state` | Groups keys that are destroyed together (analysis 9.5). |
| **Journal entry** | `sequence`, `previous`, `time`, `caller`, `subject` (pseudonym), `run`, `operation`, `keys`, `inputs` (for each key the hash given, or the SHA-256 of μ or of the statement), `outputs` (hashes of the signatures), `result` (requested, ok, denied, halted), `reason`, `hash` | Never plaintext or key material. |
| **Journal section** | `instance`, `from`, `to`, `last_hash`, `signature`, `evidence` (the entry in K13) | What K13 takes over (4.6). |
| **Destruction certificate** | `id`, `key` or `ring`, `versions`, `until` (when the data of a ring ends), `reason`, `request`, `state` (requested, executed, complete), `requested`, `executed`, `backup_free_from`, `grade` (N1 signed by the store, N2 attested by the facade), `store_proof` (if any), `signature`, `evidence` | K13 has an entry with its ID, K17 gets it as an event. |
| **Destruction list** | Certificate, extent (ring or one version), reason, and the SHA-256 of the reference of every destroyed version. For a ring whose data has ended, the SHA-256 of its name and the last number for which that holds | It is the entries `k18.key.destroyed` in K13. The database has all certificates; after a restore it takes from the chain what it lacks (6.2). |

**Keys and areas (I-15).** A key belongs to the installation or, in a ring, to one person, who can have several areas. K18 is not told of an area, because a component calls it without a token. A component keeps areas apart with data keys: it has a data key of its own for each area or for smaller groups and names the area in the `context`, so that a data key opens only where it belongs.

---

## 3. Key catalogue

Every key has a fixed purpose. A purpose belongs to exactly one component. The table is the overview; what the facade enforces is [`k18-key-rules.yaml`](../../../contracts/k18-key-rules.yaml) (4.3). The facade creates the keys of the catalogue itself. Only rings, `k01.edge-tls` and `k02.external-token` exist when their component has created them.

| Purpose | Holder | Operation | Algorithm | Rotation | Keep verification key |
|---|---|---|---|---|---|
| `k02.access-token` | K02 | sign | ML-DSA-65 | 30 days | 2 days (4.7) |
| `k02.external-token` | K02 (only created if an external system must verify a Mycelvion token; registered exception, guideline 7.6) | sign | ES256 | 30 days | 2 days (4.7) |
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

Contract `k18.key-service.v1`. All operations except the key sets require the mandatory context from the interface catalogue (mTLS, purpose, run); a person's access token is needed only for user-bound rings (4.3).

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
| Locked keys | `GET /v1/jwks/{purpose}/locked` | Versions that a halt has locked, for the component that signs with the purpose, and only if the key rule says `confirm` (4.7). It is no key set |
| Confirm signatures | `POST /v1/signatures/confirm` | Whether the journal has one call in which K18 has made exactly these signatures (4.7) |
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
6. For rings, for purposes with `keep_days` and for all that sign, except `k01.edge-tls` and what goes on without K13: this instance has compared its keys with the chain since its start (6.2). Their verification keys and descriptions wait for that, too.
7. Rate within `max_per_second`, counted per component and instance.
8. The key exists, no halt names it, and its state allows the use (4.7).
9. The key store has proven that it serves the purpose (4.11).

The journal has the reason of every refusal, except too many uses (7), which would fill it. If the reason cannot be written, the answer is `k18.halted.journal`.

**During a halt** a purpose goes on only if it is needed to see, to prove or to end the halt (K14 LLD 3.9). The key rules say so with `continues: [halt]`: tokens and data of K02, checkpoints and personal parts of K13, releases of K14, and the data and the TLS endpoint of K01. The data of K01 (`k01.data`) are above all the sessions of people: without them nobody gets a token for K14, and a halt of the installation could not be ended. During a halt K01 opens nothing else with this key that would lead further, because every other operation that uses this key is halted. The same purposes work before K14 has given its first state, because K13, K02 and K14 need them to start. A halt of the key itself stops them too. **Nothing is destroyed** during a halt or while K13 has not taken over the journal in time (4.6), whatever the rule says: nothing waits for a destruction, and nobody can undo one. Halts with the effect `read_only` stop crossing 3 and not the facade.

**Start without a cycle.** K18 needs from the rest of the platform only its own K22 certificate and the K22 trust bundle. K02 needs K18 to sign tokens, and K13 needs K18 for checkpoints, but K18 needs neither of them to answer them: component calls are decided by certificate, and only person-bound rings need a K02 token, which K02 can issue once K18 runs. Rings and signing keys wait for K13 (6.2): **when K18 starts while K13 is away and its database was not in use for five minutes, tokens, signatures and rings stand still. That is I-03 and no fault**, because K18 cannot know whether one of the keys is destroyed or locked; they go on by themselves when K13 answers. A simple restart stops nobody. K13 needs none of them to start and to be searched, only `k13.checkpoint`, which does not wait. The start order is K22, K18, K13, K02.

The key rules are part of the image of the facade, so the signature of the image covers them. An installation gets other rules only as a document of the same form that INIDIN OÜ has signed (`SignatureSet`); the facade verifies it at start-up and does not start with one that fails. Denials follow the catalogue's error model: to the outside only the class, the reason in the journal.

### 4.4 Adapters and capabilities

Every adapter reports its capabilities at start-up. The facade measures them with a probe (Keyportis pattern: what is not proven counts as absent). Any key of the store that exists already can show that an algorithm works, also one whose purpose still waits for the chain (4.3, item 6); only that purpose is not served yet.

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
- **A key that is not there** gets the same answer from Transit whether it is destroyed or was never there, and a missing engine has the same status (404) with a reason. K18 takes only the answer without a reason for a missing key.

**Is it the right store?** A store that has nothing to destroy counts a key as destroyed. For a new store, or one whose storage is not put back yet, that would be wrong: the certificate would say `executed`, and later the key would be there again. A ring that is created there would be gone with that store, together with everything that it has sealed. So right before it destroys or creates a key, the facade lets the newest keys of `k18.journal` sign a fixed text and checks the signatures with the public halves in its database. What the store has shown earlier does not count. If that fails, nothing is destroyed or created, destructions stay `requested`, and the notice `upkeep` says why. At the first start nothing can show it yet, so the keys of `k18.journal` are the first ones, and nothing else is created before them. When the store has the first of them already, and the journal does not say that an instance of this database has begun it, the store belongs to another database, and K18 creates nothing. Its keys would come back as new ones, also those that were locked for good. This costs two signatures for each new key. K13 creates at most three rings a year for each person (K13 LLD 2.3), and all other keys are fewer: with 2,000 people whose rings are all created in the first hour of a year, that is less than four signatures per second. The signature goes nowhere, so a halt or lock of these keys does not matter for it; it is in the journal like every use. A store that is only older than the database can have the keys of the journal and lack others, so both are always put back together (6.2).

**Health** (`GET /v1/health`) is `halted` while the journal cannot be written, the key store does not answer, no key of it has worked yet or K13 is too far behind (4.6), and `degraded` while it does not serve every purpose. The answer names those purposes; the reasons are in the log. A halt of K14 changes nothing here, because K14 asks for the health to find out whether keys can be used.

### 4.5 Keys per user (I-13)

- Every user with a personal store gets a ring `k12.user/<pseudonym>`. K02 creates the pseudonym; the facade knows no names. **K12 creates the ring** (`POST /v1/keys`, purpose `k12.user`) on the person's first write to the personal store, with the person's token (`sub` = that person); a second create for the same person returns the existing ring (`409`; its identifier is known), so concurrent first writes are safe.
- Unwrapping a data key from this ring is allowed only if **(a)** the calling component is K12, also when it works for an agent of the user, **and (b)** the access token names exactly this user as `sub`. An administrator role never replaces this.
- An agent acting for the user carries the user's `sub` and itself as `act`; that satisfies (b) if the delegation covers the personal store (checked by K03 before the call; the facade checks only `sub`).
- **Residual risk:** whoever administers the key store itself could use it without the facade. Countermeasures: store access separated from platform operations; store access logs are taken into the journal where the store supports it; HSM on request. The residual risk is stated in the customer documentation and in the [threat model for privileged administrators](../../operations/threat-model-administrators.md) (T-03).

### 4.6 Journal and evidence chain

- Every facade instance keeps its own hash chain in the journal (sequence number, previous hash). **Nobody goes on with a chain of somebody else:** with every new connection to the database, and after a day, an instance begins a chain with a name that was never used (`k18-<id>`). So a database that was put back cannot give the numbers of a chain away a second time, not even while K13 is away and nobody can compare.
- Every 1,000 entries or every minute, the facade signs a section with `k18.journal` (`SignatureSet`, 4.11): the chain, its first and its last entry, and the hash of the last one, which stands for all entries before it. These signatures have no entries of their own; the section is their proof.
- Before it signs, the facade follows the entries from the end of the last section. It never hands over a chain that is not what was written. Then nothing after that place gets into K13, and the facade halts like without K13.
- The facade writes every section as an entry `k18.journal.section` into K13 and repeats it until K13 has confirmed it. The key for repeats is the chain with the first entry of the section, so K13 refuses a second section with the same beginning and another content (`k13.conflict.idempotency`). After the confirmation the facade may remove entries older than 30 days, section by section and together with the signature. A chain that old has ended, so nothing of it has to stay. K13 keeps all sections.
- **After a restore** K13 can have sections of a chain that the database does not know any more. So the comparison of 6.2 also reads the sections in K13 (their type is exact like those of 6.2, so only `k18` itself writes them, K13 LLD 2.2), at the start, when the database was put back, and when K13 has refused a section. It reads them from the same time as the destroyed keys, or from an hour before the oldest entry that waits, if that is earlier. Until then nobody makes sections, unless the database was just in use; if it is an older one even so, K13 refuses a section that does not fit, as above. The sections come before the destroyed keys, and an entry about a key that cannot be used does not stop them: an instance that must not use its keys can be the one that hands over the sections of all.
  - A section whose entries are all there, with the same last hash, counts as taken over.
  - When K13 has more of a chain than the database, the facade writes `k18.journal.loss` into K13: the chain, the last entry that is still there with its hash, and the last number that K13 knows. This stands for the rest of the chain, so nothing overlaps without a word. What was used in the lost entries nobody can say; the hashes in K13 prove that they existed.
  - When the last entry of a section has another hash in the database, or is missing there although later ones exist, somebody has changed the journal. The comparison fails, and an instance that starts does not get further. Chains named `k18-<number>` are an exception: a version before this one gave their numbers again after a restore, so K13 can have the first life of such a chain and the database the second one, with other entries in the same places.
  - Of such a chain K13 refuses every section that begins where it has one already. So the facade writes `k18.journal.loss` for it, too, and hands over nothing more of it. `last` and `last_hash` are then the end of the second life, and `last` is not before `known`: K13 has the sections up to `known` of the first life, and of the second one only this hash, which stands for all its entries. An entry that somebody has changed in such a chain looks the same, so the line `entries are lost` in the log, with this `k18.journal.loss`, is the only sign of it.
  - **K13 does not compare the sections of a chain with each other.** It would take one that begins in the middle of another. Only what is written here prevents that, and whoever checks a chain compares the numbers.
  - Entries that no section had yet when the database was lost, at most those of a minute, are lost without a trace, unless the caller has kept their place and hash.
- One instance at a time keeps house for all: it makes and hands over the sections of every chain, rotates keys and finishes destructions. A lock in the database says which one it is.
- **Mutual dependency with K13:** K13 signs its checkpoints via the facade. These signatures appear in the journal like any other use. K13 includes them in the *next* checkpoint. This avoids a loop.
- If K13 is unreachable for more than 15 minutes, the facade halts (except for `k13.checkpoint`, so K13 can start again). That is I-03. What counts is the age of the oldest entry that K13 has not taken over; every instance reads it every 5 seconds, and one that does not know it yet halts. K13 needs no key of K18 to take over a section, so both get out of this by themselves.

### 4.7 Rotation and verification keys

- Rotation runs automatically per the catalogue in section 3. The new version is published in the JWKS first (as `verify_only`) and used for signing only after a lead time of 1 hour, so verifiers know it. A new wrapping key works at once, because only the facade uses it.
- For five minutes after the switch the facade still signs with the replaced version for a caller that names it: callers read the JWKS at most that late, and the version stays verifiable anyway.
- Old versions move to `verify_only`. Verification keys for permanently verifiable purposes are also stored in K13, so proofs stay verifiable even after the store is replaced.
- **How long a key of K02 stays** is the longest life of what it signs, and a day more. Access tokens live for 5 minutes, but an `id_token` lives for 8 hours, and K02 reads it again when a session is renewed. Hence 2 days: a shorter time would end sessions.
- **The number of a version is the time of its creation** in minutes since 1970, and at least one more than that of the last version. It is also none that the chain calls destroyed or locked (6.2). A count from 1 would give the same number twice: a database that was put back does not know the versions that came after the backup, and nobody can always tell it. Two keys with one reference are worse than a missing one: what the lost key has signed would look forged, and K13 names keys by their reference for good.
  - **The first version** gets such a number, too, and so does the key of a ring, although no ring is rotated by age: a ring that a restore has lost is created again, and data sealed with the lost one then has an unknown key (`not_found`) and not one that does not fit.
  - **Only the two first keys of `k18.journal` have the number 1.** By this name K18 sees that a key store belongs to another database (4.4). No backup is older than these keys, so no restore can bring their number back. One case is left: when the database and the store are both new and K13 still has its old chain, the chain gets entries by two keys with the same reference, and nothing here prevents that.
  - **A clock that is wrong** does no harm as a rule. One that is far ahead uses up numbers of which there are enough: they have 31 bits, which last for 4,000 years. One that was set back is covered by "one more than the last". But as long as the last number is ahead of the clock, the next versions only count on, and a restore can bring a number back, unless the chain calls it destroyed or locked. That is so when a clock is behind, and also after one was far ahead and was put right: when it was a year ahead, the keys made in that time count on for a year. So the notice `clock` names the version whose number is more than an hour ahead. Such a number can also be above the end of its ring (4.8): when a restore has lost the version and K18 does not know it, the end does not hold for it.
  - **Two instances at the same moment** can take different numbers. So the database lets only one version follow another one, and whoever comes second uses the version of the first. The key that they have created in the store stays there unused, like one whose creation was interrupted: K18 does not destroy it, because in the same minute both have the same name for it.
- **`k01.edge-tls`** is rotated only when K01 asks for it, because K01 binds every version to a certificate. The new version signs at once, first of all the request for its certificate, and the version before it goes on signing for K01 until K01 has changed over.
- On suspected compromise: emergency rotation via K14, by a halt of the key. The facade refuses the key at once, sets it to `locked` and publishes `k18.key.locked`. K19 follows the event and ends the open action tokens by this key. A **signing key** stays locked when the halt has ended, also after a restore, because K18 writes the lock as `k18.key.locked` into K13 (the lock itself does not wait for that): it leaves the JWKS, and a new version signs without lead time. A component stops accepting the locked version when it reads the keys again: within a minute, or five while K18 is silent. A **wrapping key** opens its data again when the halt has ended, because the data would be lost otherwise; new data goes to a new version. The instance that keeps house (4.6) looks for halted keys every 5 seconds, and every 30 seconds after a failure. A locked version that was still waiting for its time leaves that time to the next one.
- **What components do after an emergency rotation**, because nobody knows the new version beforehand. `go-trust` and `rust-trust` do it for all that check or sign through them. One place does without it: a guardian of K20 checks the prohibitions with keys that are up to a minute old. That is safe: it takes no list signed with a key that it does not know, goes on with the list it has, and asks again after a minute ([K20 LLD](../K20-guardians/lld.md) 2.6).
  - A signature by a version that a component does not know is no refusal yet. It reads the keys once more, and only then decides. If K18 does not answer, it halts (`halted.keys`). A version that is older than one it knows is refused at once.
  - Anybody can invent versions. So a component looks at most ten times a second for each purpose, whoever asks, and all that wait share the answer. The pause is no longer than that, because K03 has two seconds for a decision, and a look at K02 can wait for one at K18. Calls with a known version do not wait.
  - The holder of a key may still name the locked version when it signs. The facade answers `k18.halted.halt` as long as the halt lasts, and `k18.forbidden.state` afterwards. The holder then reads the keys again and signs once more with the new version, once only. Without a new version it halts (`halted.keys`), also when the halt of the key has ended already.
- **What still counts of a locked key.** A few signatures have to count after their key was locked: without its last checkpoint the evidence chain cannot go on (K13 LLD, L13-8). Its age proves nothing, because a leak can be older than the lock. So the question is whether K18 has made the signature. The key rule says with `confirm` for which purposes K18 answers it, for now only `k13.checkpoint`, and only to the component that signs with the purpose.
  - `getLockedKeys` lists the locked versions with the time of the lock, or without it while a halt names a version that is not locked yet. A locked key is never in a key set, and this answer is none.
  - `confirmSignatures` says `made` when **one** entry `ok` of the journal has all signatures of the call, by their hashes, with their key versions and inputs. A signature leaves K18 only after this entry is durable (4.2), so `made` is certain, and what somebody has signed with a stolen copy of the key is not in it. **The limit:** K18 checks that the entry fits its own hash, not that it belongs to the chain that K13 has. Whoever has the stolen key and can also write into the database of K18, or has the certificate of K13, can get around it.
  - `not_found` does not say that somebody else has signed. The entry can be older than 30 days (4.6), or the database has lost it: after a restore, or when a standby took over that did not have it yet. A journal that cannot be read is an error and never `not_found`.
  - Both only read. An answer has no entry, a refusal has one. They go on during every halt and without K13, because the evidence chain needs them to start. Questions about signatures have a rate of their own, as high as that of the purpose.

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
  F->>K13: Entry k18.key.destroyed with the certificate's ID and the hashes of the references
  F-->>A: Destruction certificate
```

- **Rings only:** the operation destroys the ring of a person, or one version of its key after a compromise. Keys of the installation end by rotation: a version that no longer has to verify or open anything is destroyed by the facade itself.
- **Versions that nobody needs:** when the time in which a replaced version still verifies is over (`keep_days` of its rule), the instance that keeps house (4.6) destroys it in the same way, with the reason `replacement`, a certificate and an entry in K13. Purposes without such a time keep their versions. A purpose with destroyed keys keeps its rule and its `keep_days` as long as a backup can have these keys: without them K18 takes the entry about a key that comes back for one about something that it never destroys, and the comparison fails (6.2).
- **Legal hold:** before destroying a ring for `data_subject_erasure` or `retention_end`, the facade asks K17 for active holds on the person (`GET /v1/legal-holds?pseudonym=`). It also asks when the ring is that of an external party; the answer is empty then, because no hold can name one (K17 LLD 3.1). A hold names the components that have to keep the data of the person, and a ring counts as data of the component in its purpose, e.g. `k12.user` of K12. When a hold names this component, the destruction is refused (`k18.conflict.legal_hold`, 409). Without an answer of K17 nothing is destroyed (`k18.halted.provider`, 503). Destructions for `compromise` or `replacement` are never held.
- **How far it is:** `requested` means that the versions are locked, so nobody can use them any more. `executed` means that the store has destroyed them, and `complete` that no backup has them either. The facade signs the canonical JSON of the certificate with both keys of `k18.journal` once the store has confirmed; state, signature and the entry in K13 are not part of what is signed.
- **The entry in K13** names every version by the SHA-256 of its reference. When the data of a ring ends, its certificate and this entry name all versions that the ring ever had, also those that were destroyed before for another reason, earlier or later than what is left: a restore can bring them back, and the end of the data holds for them, too. For another reason the certificate names only what was left, and the entry also the versions before it. A field of this kind takes 200 values: from its 201st version on K13 would refuse the entry about a ring. A ring gets a new version only after a halt, a compromise or its end, so it never comes near. The name of a ring has the pseudonym of its holder, and entries stay for good. Whoever knows the name of a key finds its destruction; nobody finds a name.
- **A repeat** with the same request and the same ring or key returns the same certificate as it is by then, and destroys nothing more.
- **When data ends** (`data_subject_erasure`, `retention_end`), every request gets a certificate of its own, whether K18 knows versions of the ring that are left, only destroyed ones, or none at all. Nobody can tell what a restore has lost: the ring, its newest version, or a destruction for `compromise`, after which a restore would only lock it. So the end holds **for all versions up to a number**, which the certificate and the entry in K13 name (`until`):
  - `until` is the highest version that K18 knows, or the number of two minutes ago (4.7) if that is higher. `versions` names those that K18 knew and can be empty. That is no proof that there was a ring: it never existed, or a restore has lost it.
  - When the key store has nothing left to do, `executed` is the time of the order. `backup_free_from` is then later than it had to be, never too early. A legal hold counts as for any other request.
  - **What comes back** with a later backup is destroyed again up to this number (6.2). A call that names such a version learns that it is destroyed (`k18.forbidden.destroyed`), also when K18 does not know it, so its owner can give up what it has sealed.
  - **A ring that is made later lives.** Its number is the time, and always higher than every end of this ring, whatever the clock says. The two minutes are for a ring that is made at the same moment. Numbers are whole minutes, so more than one minute is certain: the clocks of two instances differ by less, and no creation takes that long. The price is a ring that was made less than two minutes before the order and that a restore or a standby has lost since; the end does not hold for it.
- **For another reason** a request that finds nothing left to destroy gets the newest certificate of this ring or key that names its last version, whoever asked for that one: the caller may have lost an answer, or a restore the request. For a version this can be the certificate of its whole ring. When K18 knows of no such ring or key, the answer is `k18.invalid.not_found`.
- **After a compromise** the key itself is usually halted. That does not stop its destruction. The aim is that nobody uses the key any more, and not that its data ends. When a restore brings back a wrapping key that was destroyed for this reason, together with data that is sealed with it, K18 therefore only locks it, gives new data a new version, and shows the certificate in the notice `decision`. A person decides: they order the destruction again, or have the data moved to a new key first (L18-8).
- **Grade N1:** the store delivers its own signed certificate (Sigillarch). It is included unchanged.
- **Grade N2:** the store only confirms (OpenBao, PKCS#11). The facade attests the destruction with its own signature.
- **Key Vault:** the key is deleted and, if purge protection allows it, purged immediately. Otherwise `backup_free_from` names the end of the retention period. Until then the key is locked in the facade. Whether this is equivalent for the customer is clarified with the first customer at site A (L18-2).
- A certificate is never reported as "complete" while `backup_free_from` lies in the future. K17 shows both times.
- **If the store does not answer, or does not show that it is the right one (4.4)**, the certificate stays "requested", the ring is locked from that moment on, and the facade tries again until the store has confirmed. The same holds for the signature and for the entry in K13. A minute after the request the instance that keeps house takes over whatever is not finished.
- **After its destruction** a ring can be created again, for example when the evidence chain has to name the person once more. Until then a call that names no version learns that there is no such ring (`k18.invalid.not_found`), so its component knows that it has to create one. A ring is created only after the comparison with the evidence chain (6.2). It starts with a new version, whose number no other one ever had (4.7); nothing that was wrapped before opens again, and a new erasure needs a new request.

### 4.9 Component certificates (from K22)

- Component certificates no longer come from K18. K22, the platform's certificate authority built from Catenarch (ADR-0021), issues each component a certificate with the ID `spiffe://<installation>/<component>`, ML-DSA-65 keys and signatures (RFC 9881), lifetime 24 hours, renewal after 16 hours. TLS between components uses `X25519MLKEM768` only (interface catalogue, section 3).
- K18 is a consumer of K22 like every other component; its CA keys are in K22's own key store, not in K18.S. This removes the cycle in which K18 issued the certificates it then checked.
- K18 still provides the package and operations around K22 (Helm chart, backup, updates).

### 4.10 Failure cases

| Case | Behaviour |
|---|---|
| Store unreachable | `k18.halted.store` (503, retryable). No fallback key. Event to K14 and K15. |
| Store answers, but does not have the keys of the database | Nothing is destroyed or created (4.4); keys that it does not have answer `k18.halted.store`. The README of the unit says how to go on. |
| Journal not writable | `k18.halted.journal` (503). No operation is executed. |
| K13 unreachable for more than 15 minutes | Halt except `k13.checkpoint` (4.6). |
| Keys not yet compared with the destruction list | `k18.halted.evidence` (503) for rings and what signs; `k01.edge-tls`, `k13.checkpoint`, `k18.journal` and everything for data work. A restart without K13 goes on with a database that was just in use (6.2). |
| No current state of K14 | As during a halt (4.3): `k18.halted.halt_state` (503). |
| Caller not authorised | `k18.forbidden.rule` (403). Reason only in the journal. |
| User-bound, `sub` does not match | `k18.forbidden.rule` (403), same answer as above. |
| Key not made yet: K18 creates the keys of its catalogue at the first start or after an update, most of them only after the comparison with the evidence chain | `k18.halted.store` (503, retryable), also for the verification keys. The caller asks again. `k18.invalid.not_found` is a final answer: nobody is about to make the key. |
| Key locked, also while its destruction is `requested` | `k18.forbidden.state` (403). |
| Key destroyed, also one that K18 does not know and whose ring has ended up to its number or a later one (4.8) | `k18.forbidden.destroyed` (403). Only who may use the key learns that. What the key has wrapped is lost for good, so its owner can give it up, e.g. K12 a personal store (K12 LLD 2.3). |
| Rate exceeded | `k18.halted.rate` (429, retryable). |
| Ring exists already; legal hold | `k18.conflict.exists` and `k18.conflict.legal_hold` (409). |
| K17 does not say whether there is a legal hold | `k18.halted.provider` (503). Nothing is destroyed. |
| Adapter reports a capability, probe fails | Capability counts as absent. The purposes that need it are reported as degraded and answer `k18.halted.store`; all others work. |

### 4.11 Post-quantum signatures

- **Dual signatures:** for purposes marked "A **and** B" the facade signs the hash (ES256) or the statement (Ed25519) with the classical key and the external μ with the ML-DSA key, writes one journal entry for both and returns both. Callers deliver them as a JWS JSON serialization with two signatures (`SignatureSet` in `common.yaml`). Verifiers require **both**; a signature set with only one is invalid.
- **Store without ML-DSA (K18-D7):** the facade generates the ML-DSA key with `aws-lc-rs`, stores it only wrapped by an AES-256 key of the store (`k18.pq-wrap`), unwraps it into locked memory for at most 5 minutes, and zeroises it afterwards. The classical part of a dual signature stays in the store, so a forger needs both. For ML-DSA-only purposes (tokens, workload CA) this key is the only one; customers who require hardware protection for them choose a store with ML-DSA (OpenBao 2.7 or later, Sigillarch, an HSM with ML-DSA). The capability report names the source of each signature.
- **Probe:** at start-up the facade signs and verifies a test vector per purpose and algorithm, or wraps and unwraps a data key; a purpose whose algorithms cannot be served is reported as degraded and refused, never downgraded to classical-only. The keys of `k18.journal` come first (4.4), and a store that cannot have both of them gets no key at all: without them nothing gets into K13, and everything would stop after 15 minutes anyway (4.6). It gets another chance every 30 seconds, and within seconds in the instance that has created a new key for it, for example after a restore has locked the last one (4.7). A purpose whose keys exist only later (rings, keys on request) is served as soon as its algorithm has worked for another purpose.

---

## 5. Package

Moved to [part 4](lld-operations.md), with the numbers 5.1 to 5.6.

## 6. Operations

Moved to [part 4](lld-operations.md), with the numbers 6.1 to 6.5.

---

## 7. Security

| Threat | Countermeasure |
|---|---|
| A component misuses another's key | Key rules per purpose and component; mTLS ID; journal |
| Theft of a private key | Keys never leave the store, except ML-DSA keys of a store without ML-DSA, which are unwrapped into locked memory for at most 5 minutes (K18-D7, 4.11); otherwise the facade sees only hashes; emergency rotation via K14 |
| Forged update | cosign verification by Flux; INIDIN OÜ verification key in the package and published separately |
| Administrator reads the personal store | User-bound rings (4.5); residual risk documented |
| Restore brings back deleted data | Destruction list reapplied after every restore, and nothing that can end works before (6.2) |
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
| Failure | Switch off store, journal and K13 one at a time; expected: halt, no fallback key. Exchange the store for one without keys; expected: nothing counts as destroyed |
| Updates | Each version: installation n-1 → n → rollback → n on k3s and AKS in CI |
| Restore | Backup, destroy a ring, restore, with a PostgreSQL that is put back; expected: ring stays destroyed, no number of a version comes again, nothing that can end works before the comparison |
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
| L18-8 | How does a person let a locked wrapping key open its data again after a restore (4.8)? | An operation for two people that opens it for a limited time, so that the component of the purpose seals its data with the new version; K18 then destroys the key. Until then a person can only order the destruction |
| L18-9 | How fast does a version of `k18-keys` come that knows an entry which somebody else has written (6.2), and who approves it? Until then every instance that starts stays closed for tokens, signatures and rings | A release that adds nothing but the hash of this one entry, with a second reviewer as for every change about keys (guideline 6.6), after the operator has found out who wrote it. The time is a promise to customers, so people decide it before the first installation is in use |
| L18-10 | How does a person get on whose ring was created after the backup and is gone with a restore (6.2)? Today an administrator has to delete a row in the database of K12 | K12 tells the person that the store cannot be opened, and lets them give it up themselves. K12 then has the ring destroyed: K18 enters its end although it does not know the ring (4.8), says from then on that it is destroyed, and K12 begins a new store. A later backup does not bring the old one back |
| L18-11 | How does an installation go on when the key store lacks the newest key of `k18.journal`, and no backup has the database and the store from the same time (4.4)? Rotation, new rings and destructions stand still, and after 15 minutes without a signed section all other keys, too (4.6) | An operation for two people that notes named versions as lost, with an entry in K13. Lost is not destroyed: no certificate counts them as such. K18 then creates new versions, and what the lost ones have sealed does not open any more. Nothing of that happens by itself |
| L18-12 | When only the database is put back, against 6.2, the store has versions that the database does not know. Nobody uses them any more (4.7), so what they have sealed after the backup does not open. But nobody destroys them either: when their ring ends, its certificate says nothing about them, although the store still has them | After a restore K18 looks once in the store for keys that its database does not know, and puts them into the table as locked. Then the end of a ring takes them along, and people decide about what they have sealed (as for L18-11). A key that an interrupted creation has left there is found in the same way; it has never sealed or signed anything |
| L18-13 | How does K01 come to a new key of its edge after a restore in which the comparison has locked the one that it uses (6.2)? Only K01 rotates `k01.edge-tls` (4.7), and its component does not use this key yet | K01 asks for the version after its own when K18 refuses that one as locked, and gets a certificate for it before it goes on. Decide together with the component of K01 that uses the key |
| L18-15 | How many certificates and entries may one erasure make (4.8)? K17 names `k02.order`, `k12.user`, and `k13.person` for three retention classes in every year since 2026, and K18 now proves the end of each, also of those that never were: 8 in 2027, 35 in 2036, and twice as many when K02 erases late (K17 LLD 3.4). That is three more every year without an end | K17 leaves out the years before the evidence chain of the installation began, and those whose longest period is over, once K13 ends personal parts with their period (K13 LLD 2.3) |

---

## 10. Deviations

| Design | Code | Reason |
|---|---|---|
| The restore as a run that K18 leads, and its announcement `k18.restore` (6.2) | People go through [Restore from a backup](../../operations/restore.md) by hand. Nobody sends the event, so K19 compares its ledger only when it starts | Not built yet. Such a run has to ask K18, K02, K13 and K17 whether each has done its part, and not all of them can say so |
| The other items of the readiness check (5.5) | Only what people confirm (R-12 to R-14, R-17, R-18), and for every item what to do; everything else is `unknown` | Not built yet |
