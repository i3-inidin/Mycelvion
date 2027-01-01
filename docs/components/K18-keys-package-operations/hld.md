# K18 Keys, package and operations: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.6 (secrets as a part of K18.O, 2 and 4; keys and areas, 6; ADR-0020; feature switches, ADR-0028; secrets held by components, ADR-0038) |
| **Build stage** | 1 (base of all components) |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K18, 7.2, I-03, I-09, I-13, I-15, I-20; [ADR-0002](../../decisions/ADR-0002.md), [ADR-0011](../../decisions/ADR-0011.md), [ADR-0016](../../decisions/ADR-0016.md), [ADR-0017](../../decisions/ADR-0017.md); analysis section 9 (Sigillarch) |
| **LLD** | [lld.md](lld.md), part 2 [lld-features.md](lld-features.md) (feature switches), part 3 [lld-secrets.md](lld-secrets.md) (secrets, ADR-0038), part 4 [lld-operations.md](lld-operations.md) (package and operations) |

## 1. Purpose

K18 is the foundation on which every other component runs. It has three parts:

| Part | Question it answers |
|---|---|
| **K18.S Key service** | Who may use which key to sign, encrypt or decrypt what, and how is a key destroyed with proof? |
| **K18.P Package** | How does Mycelvion reach a customer verified and complete, at each of the three deployment sites? |
| **K18.O Operations** | How does an installation stay current, secure, backed up and reversible, and which switchable features has the operator turned on? |

## 2. Responsibility

**K18.S Key service**

- Offers all components **one** interface to sign, to wrap and unwrap data keys, and to destroy keys with proof (ADR-0017).
- **Never** releases a private key or a wrapping key. Components only get signatures, or unwrapped data keys for a short time.
- Enforces the key rules: which component may use which key for which operation.
- Connects replaceable key stores: **Sigillarch**, **OpenBao**, **Azure Key Vault or Managed HSM**, and **HSMs via PKCS#11**.
- Publishes the verification keys (JWKS) and keeps old verification keys as long as proofs signed with them must remain verifiable.
- Holds the key rings per user for personal storage (I-13) and the keys for personal parts of the evidence chain (K13).
- Keeps the list of destroyed keys and reapplies it after every restore (I-09).
- Decides on key use by the caller's K22 certificate; component certificates come from K22, not from K18 (ADR-0020, ADR-0021).

**K18.P Package**

- One Helm chart `mycelvion` with sub-charts per component and profiles per size and deployment site.
- Signed container images with SBOM and provenance; licence check against the allow list (ADR-0011).
- An offline package for installations without internet.
- An Azure variant for deployment site A.

**K18.O Operations**

- Automatic, frequent and reversible updates with health checks and automatic rollback.
- Backup and restore with regular drills.
- Network boundaries: the default is "deny all"; each component may reach only its named targets.
- Baseline observability (OpenTelemetry) on which K15 builds.
- Access by us only time-limited, approved by the customer and recorded in the evidence chain.
- **Feature switches** (ADR-0028): the signed feature catalogue of switchable features and hard limits; the operator's on and off state per area; easy deactivation, deliberate activation; every change evidenced in K13.
- **Secrets** (ADR-0038): the credentials that components present to systems outside. Only the component that holds one reads it. People store, replace and destroy them and never see them again. Every read and every change is evidenced in K13.

## 3. Boundaries

- K18 does **not** decide whether an action is allowed (K03, K11, K19). It only checks whether the calling component may use the key for this operation.
- K18 issues **no** tokens. K19 and K02 build their tokens themselves and only have the signature produced by K18.
- K18 does **not** choose the data stores of K09, K12 and K13. It sets the frame: run as containers, encrypt with keys from K18.S, back up via K18.O.
- K18 does not operate keys that the customer manages themselves at the customer. It only connects them.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Key service: sign, wrap, unwrap, create key, rotate, destroy, health; which keys are locked, and whether a signature is its own | `k18.key-service.v1` |
| Provided | Verification keys (JWKS), public within the installation, also outside for target systems and guardians | `k18.verification-keys.v1` |
| Provided | Events: key created, rotated, destroyed; restore; update | `k18.events.v1` |
| Provided | Operations: version, health, maintenance window | `k18.operations.v1` (planned) |
| Provided | Feature switches: catalogue, state per area, activation and deactivation | `k18.features.v1`, `k18.feature-catalogue.v1` |
| Provided | Secrets: credentials of components for systems outside, their versions and their destruction | `k18.secrets.v1` |
| Used | Key stores: Sigillarch (REST), OpenBao (Transit), Azure Key Vault (REST), HSM (PKCS#11) | Adapters in the LLD |
| Used | K13 evidence chain: every key use and change | `k13.evidence.v1` |
| Used | K14 kill switch: halt of single keys or the installation | `k14.halt.v1` |

## 5. Dependencies

K18 is the base and needs no other component to start. There is a mutual dependency with K13: K13 has its checkpoints signed by K18, and K18 writes its uses into K13. The LLD resolves this with a separate, chained journal in K18.S that K13 takes over afterwards (LLD 4.6).

## 6. Invariants carried by K18

| Invariant | K18's contribution |
|---|---|
| I-03 Nothing takes effect outside without proof | No signature leaves K18.S before the use is durably written to the journal. Without the key service nobody signs; the crossings halt. |
| I-09 Deletion propagates | Key destruction with proof; the list of destroyed keys survives every restore. |
| I-13 Personal store only for the user | A user's data key is unwrapped only if the access token names this user as `sub`. Administrator roles are not enough. |
| I-15 Areas separated | Keys per installation and per person. K18 is told of no area; components keep areas apart with data keys of their own, bound to their area (LLD 2). |
| I-20 No mandatory dependency on a cloud provider | Every key store is replaceable; each deployment site has a store without vendor lock-in. |
| I-21 Contracts before code | All interfaces in `contracts/`. |

## 7. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K18-D1 | A dedicated **facade** in front of replaceable key stores instead of direct connection per component | Uniform rules, one journal, one behaviour on failure; ADR-0017 requires replaceability |
| K18-D2 | Facade in **Rust** | Cryptography and memory safety; same stack as Sigillarch and Mnemosarch, whose connectors can be adopted (ADR-0016) |
| K18-D3 | Default store per site: A Key Vault/Managed HSM, B HSM or Sigillarch, C Sigillarch; small (k3s) OpenBao | Sigillarch runs only on dedicated VMs (analysis 9.6); OpenBao is available as a container |
| K18-D4 | **Post-quantum by default** (ADR-0018): internal tokens and component certificates (from K22) with ML-DSA-65; everything verified longer than a year signed twice (Ed25519 or ES256 **and** ML-DSA-65); classical-only only for keys whose verifier is an external system, as a registered exception | Tokens and certificates are internal mechanisms we verify ourselves; proofs must stay verifiable for years (guideline 7) |
| K18-D7 | If a store cannot sign ML-DSA, the facade signs the ML-DSA part itself (`aws-lc-rs`) with a key wrapped by the store; the classical part stays in the store | Post-quantum wherever technically possible, without waiting for every store; a forger needs both keys (K18 LLD 4.11) |
| K18-D5 | Updates via **Flux** with signature verification; database changes only in two steps (expand, later contract) | Rollback must always be possible (ADR-0002) |
| K18-D6 | One Helm chart for all deployment sites, differences only via profiles | One package per customer (ADR-0002) |

## 8. Risks

| Risk | Countermeasure |
|---|---|
| Key service outage stops all crossings | Several facade instances; highly available store in the "standard" profile; halting is intended behaviour (I-03) |
| Key Vault does not destroy immediately (soft-delete retention 7 to 90 days) | The certificate names the date from which the key is finally gone; check in the LLD (L18-2) |
| The key store's administrator could use user keys | User keys usable only through the facade; store access separated from platform operations; HSM if needed; residual risk documented |
| Sigillarch has no container package | OpenBao for small installations; container package for Sigillarch as an open point (L18-1) |
| Contract breaks during updates | n-1 rule from the interface catalogue; contract tests in CI |
| A legally restricted feature is switched on by accident | Deliberate activation (typed phrase, reason, jurisdictions, fresh sign-in, two calls, optional second person); default off; evidenced (ADR-0028) |
