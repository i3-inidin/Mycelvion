# 7. Post-quantum cryptography

Everything Mycelvion builds **MUST** be post-quantum safe in encryption and communication. This chapter says what that means in practice, aligned with the K18 key service and the K19 token service.

## 7.1 Why now

- **Harvest now, decrypt later.** Traffic and backups recorded today can be decrypted once a large quantum computer exists. Organisational knowledge stays sensitive for many years, so confidentiality must be quantum-safe now.
- **Long-lived proofs.** Evidence entries, checkpoints, execution receipts and audit packages must stay verifiable for years. A signature that can be forged later is worthless as proof later.
- **Deadlines.** The EU coordinated roadmap (June 2025) asks Member States to start the transition by the end of 2026 and to move high-risk use cases by the end of 2030. NIST IR 8547 (final, October 2026) deprecates RSA, ECDSA, EdDSA and (EC)DH after 2030 and disallows them after 2035. Identity, authorisation and evidence are high-risk use cases, and the platform is being built now, so it is built post-quantum safe from the start.

## 7.2 Principles

1. **Hybrid during the transition.** Key exchange and long-lived signatures combine a post-quantum and a classical algorithm, so that security holds as long as either holds. Pure post-quantum is allowed where a standard defines it; classical-only is not allowed for confidentiality.
2. **Standardised algorithms only:** ML-KEM (FIPS 203), ML-DSA (FIPS 204), SLH-DSA (FIPS 205), plus AES-256, SHA-2 and SHA-3. FN-DSA (FIPS 206) and HQC are not used until their standards are final and our libraries support them.
3. **No own cryptography.** No home-made primitives, protocols, padding or random number generators.
4. **Post-quantum automatically, classical only by exception.** Every key purpose, TLS endpoint and token type is configured post-quantum by default. Mycelvion's own mechanisms (tokens, DPoP proofs, workload certificates, receipts, journals) are internal, so we build and verify them post-quantum ourselves instead of waiting for the wider ecosystem. A classical-only algorithm is allowed only at an **external interface** whose other side cannot handle post-quantum yet (7.4), and only as a registered exception (7.6).
5. **Crypto agility** (7.6): algorithms are configuration, every artefact names its algorithm, and changing an algorithm is a rotation, not a rewrite.

## 7.3 Algorithms

| Use | Required for new code | Also allowed | Not allowed |
|---|---|---|---|
| Key exchange in TLS | `X25519MLKEM768` | `SecP384r1MLKEM1024` where a customer requires NIST curves | classical-only groups between Mycelvion components; FFDH; TLS 1.2 or older internally |
| Key encapsulation in applications (HPKE, exports, backups to a third party) | ML-KEM-768 combined with X25519 | ML-KEM-1024 for data that must stay confidential beyond 2040 | RSA key transport; ECDH or X25519 alone |
| Long-lived signatures (verified longer than one year) | dual: Ed25519 or ES256 **and** ML-DSA-65 | ML-DSA-87; SLH-DSA for offline roots of trust and release signing | classical-only |
| Short-lived signatures inside Mycelvion (access tokens, action tokens, DPoP proofs, workload certificates) | ML-DSA-65 | dual ES256 + ML-DSA-65 while a token is also read by an external verifier | classical-only; RSA; HS256 between components |
| Signatures verified by external systems (e.g. tokens towards Microsoft Graph or an external IDM) | whatever post-quantum option the other side supports | ES256 or EdDSA, as a registered exception (7.6) | RSA below 3072 bits |
| Symmetric encryption | AES-256-GCM | ChaCha20-Poly1305 (256-bit key) | AES-128 for stored data; unauthenticated modes (CBC, CTR without MAC) |
| Hashing | SHA-256 | SHA-384, SHA-512, SHA3-256 (as `Hash` in `common.yaml`) | MD5, SHA-1 |
| Key derivation | HKDF-SHA-256 or HKDF-SHA-384 | | home-made constructions |

Grover's algorithm only halves the strength of symmetric keys and hashes, so AES-256 and SHA-256 stay adequate.

## 7.4 Communication

- **TLS 1.3 only** for every connection between Mycelvion components and on every endpoint Mycelvion serves. TLS 1.2 is allowed only towards external target or source systems that cannot do better; the connector documents it and records it in the evidence entry.
- **Between components (mTLS):** servers **MUST** accept only hybrid groups (`X25519MLKEM768`). There is no classical fallback inside an installation. A contract test asserts the negotiated group.
- **At the door (K01) and towards outside systems (K09, K10, K11):** offer `X25519MLKEM768` first. Classical handshakes from clients that cannot do hybrid are accepted only for data classes the K03 catalogue allows, are counted in the metric `mycelvion.<kNN>.tls.classical_handshakes`, and are driven towards zero.
- **Certificates inside an installation:** workload certificates from `k18.workload-ca` are ML-DSA-65 (`rustls` with `aws-lc-rs` verifies ML-DSA certificates by default). Classical certificates are used only on endpoints that external clients reach and only while those clients cannot verify ML-DSA.
- **Operations access:** SSH uses a hybrid key exchange (`mlkem768x25519-sha256`); tunnels either use a hybrid key exchange (IKEv2 with additional ML-KEM exchanges per RFC 9370) or carry only traffic that is already protected by hybrid TLS.
- **Messages and exports** that leave the installation encrypted (audit packages, backups to another site) use HPKE with a hybrid ML-KEM-768 + X25519 KEM.

## 7.5 Data at rest

- Envelope encryption as designed in K18: data keys per object group, encrypted with AES-256-GCM, wrapped by a key-encryption key that never leaves the key store.
- Key wrapping is symmetric (AES-256-GCM or AES-KW). Wrapping data keys with RSA **MUST NOT** be used.
- Destruction of a key ring (I-09, crypto-shredding) remains the way to delete data; this is quantum-safe because no public-key step is involved.

## 7.6 Crypto agility

- **Business code names purposes, not algorithms.** A service asks K18 to sign for `k13.checkpoint`; K18 maps the purpose to algorithms. Algorithm names appear only in K18, in the approved libraries and in configuration.
- **Every artefact names its algorithm:** JWS `alg` and `kid`, hash prefix (`sha256:`), key version in `KeyRef`. Old artefacts stay verifiable after a change.
- **Verifiers use an allowlist** of algorithms per purpose and never trust the `alg` of an incoming message on its own.
- **Approved libraries:** Rust `rustls` with `aws-lc-rs`; Go `crypto/tls` and `crypto/mlkem` (Go 1.24 or later); Python and TypeScript use TLS from a runtime linked against OpenSSL 3.5 or later and do no application-level cryptography themselves, they call K18. Any other library needs an ADR.
- **Cryptography bill of materials (CBOM):** every release lists algorithms, key purposes, protocols, libraries and versions in CycloneDX format, so that a broken algorithm can be found everywhere within hours.
- **Classical exceptions are registered:** each place where an external interface forces a classical-only algorithm is listed in the LLD of the component that owns the interface (section "Deviations"), with the external party, the reason, a metric of its use and a review date. The CBOM marks it. The list is reviewed with every release and may only shrink.
- **Rotation is rehearsed:** an algorithm change is a K18 rotation and is tested in staging before each release that touches cryptography.

## 7.7 Transition and known gaps

New code follows 7.3 immediately, with post-quantum algorithms as the default configuration. The existing designs predate this chapter; these gaps are closed in the named documents:

| No. | Gap | Required change | Where | By |
|---|---|---|---|---|
| PQ-1 | `k19.action-token` and `k11.receipt` sign with ES256 only, but their verification keys are kept permanently because receipts are proofs | Action tokens are signed with ML-DSA-65; receipts are dual-signed (ES256 + ML-DSA-65) | K18 LLD key table, K11 and K19 LLD | stage 1 go-live |
| PQ-2 | `k11.rule-document` and `k18.journal` are signed with Ed25519 only, kept permanently | Dual signature Ed25519 + ML-DSA-65 | K18 LLD | stage 1 go-live |
| PQ-3 | `k13.checkpoint` gets ML-DSA-65 only "if the store supports it" (L18-3) | ML-DSA-65 is mandatory; a key store without it is not acceptable for this purpose | K18 and K13 LLD | stage 1 go-live |
| PQ-4 | Access tokens are ES256 (K02-D5, K18-D4); DPoP keys are P-256 or Ed25519 (K02 contract) | Access tokens and DPoP proofs inside Mycelvion use ML-DSA-65 (JWS `alg` as in the IETF specification for ML-DSA in JOSE); tokens that an external system must verify are a registered exception | K02 LLD and contracts, K18 LLD | stage 1 go-live |
| PQ-5 | Azure Key Vault standard tier wraps with RSA | Deployment site A uses Managed HSM or symmetric wrapping | K18 LLD | stage 1 go-live |
| PQ-6 | TLS groups for mTLS are not specified; `k18.workload-ca` issues ES256 certificates | Add the rules of 7.4 to the interface catalogue section 3; workload CA and certificates become ML-DSA-65 | interface catalogue, K18 LLD | stage 1 go-live |
| PQ-7 | Qualified time stamps (RFC 3161) are classical signatures from external providers | Rely on the dual checkpoint signature; re-time-stamp with post-quantum time stamps once qualified providers offer them | K13 LLD | open |

## 7.8 Sources

- NIST FIPS 203, 204, 205 (August 2024); NIST IR 8547, *Transition to Post-Quantum Cryptography Standards* (final, October 2026).
- RFC 10024, *Post-Quantum Traditional Hybrid Key Agreement Mechanisms for TLS 1.3* (August 2026): `X25519MLKEM768` is the recommended group.
- European Commission and NIS Cooperation Group, *A Coordinated Implementation Roadmap for the Transition to Post-Quantum Cryptography* (June 2025).
- ENISA, *Post-Quantum Cryptography: Current state and quantum mitigation*; ENISA PQC webinar on Estonia's approach.
