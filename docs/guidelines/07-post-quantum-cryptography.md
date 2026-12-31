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
- **Certificates inside an installation:** component certificates from K22 (ADR-0021) are ML-DSA-65 (`rustls` with `aws-lc-rs` verifies ML-DSA certificates by default). Classical certificates are used only on endpoints that external clients reach and only while those clients cannot verify ML-DSA.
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
- **Approved libraries:** Rust `rustls` with `aws-lc-rs`; Go `crypto/tls`, `crypto/mlkem` and `crypto/mldsa` (Go 1.27 or later); Python and TypeScript use TLS from a runtime linked against OpenSSL 3.5 or later, call K18 for signing and wrapping, and verify ML-DSA signatures only through the shared library decided under K18 L18-7. Any other library needs an ADR.
- **Go enforces it for the whole process:** the `go.mod` of every Go service sets `tlsauth=pq` and `tlskex=pq` in its `godebug` block (Go 1.27.5 or later), so that no connection of the process can be classical, whatever its configuration says. A service with a registered classical exception leaves out only the setting that the exception needs.
- **Cryptography bill of materials (CBOM):** every release lists algorithms, key purposes, protocols, libraries and versions in CycloneDX format, so that a broken algorithm can be found everywhere within hours.
- **Classical exceptions are registered:** each place where an external interface forces a classical-only algorithm is listed in the LLD of the component that owns the interface (section "Deviations"), with the external party, the reason, a metric of its use and a review date. The CBOM marks it. The list is reviewed with every release and may only shrink.
- **Rotation is rehearsed:** an algorithm change is a K18 rotation and is tested in staging before each release that touches cryptography.

## 7.7 Transition and known gaps

New code follows 7.3 immediately, with post-quantum algorithms as the default configuration. The designs written before this chapter had the gaps below; they were closed in the designs and contracts on 14 Dec 2026. What remains open is tracked as open points in the LLDs.

| No. | Gap | Resolution | Where | State |
|---|---|---|---|---|
| PQ-1 | Action tokens and receipts signed with ES256 only, receipts kept permanently | Action tokens ML-DSA-65; receipts dual-signed (`SignatureSet`) | K18 LLD 3, K19, K11, K20 LLD, contracts | resolved in design |
| PQ-2 | Rule documents, policies, halt releases, proof packages, marketplace packages and the K18 journal signed with Ed25519 only, kept permanently | Dual signature Ed25519 + ML-DSA-65 | K18 LLD 3, contracts | resolved in design |
| PQ-3 | Checkpoints got ML-DSA-65 only "if the store supports it" (L18-3) | ML-DSA-65 mandatory; OpenBao 2.7 signs it natively, for stores without ML-DSA the facade signs with a store-wrapped key (K18-D7) | K18 HLD and LLD 4.11, K13 LLD | resolved in design |
| PQ-4 | Access tokens ES256, DPoP keys P-256 or Ed25519 | ML-DSA-65 for access tokens and DPoP; `k02.external-token` (ES256) only for external verifiers, as a registered exception | K02 HLD and LLD, contracts | resolved in design |
| PQ-5 | Azure Key Vault standard tier wraps with RSA | Only Managed HSM with AES wrapping is supported | K18 LLD 4.4 | resolved in design |
| PQ-6 | TLS groups for mTLS unspecified; workload CA ES256 | `X25519MLKEM768` only between components, ML-DSA-65 workload certificates, header limits for larger tokens | interface catalogue 3, K18 LLD 4.9 | resolved in design; L18-6 checks every TLS stack |
| PQ-7 | Qualified time stamps are classical signatures from external providers | Evidence rests on the dual checkpoint signature; stamps are renewed once qualified post-quantum time stamps exist | K13 LLD 4.2 | open, depends on providers |

## 7.8 Sources

- NIST FIPS 203, 204, 205 (August 2024); NIST IR 8547, *Transition to Post-Quantum Cryptography Standards* (final, October 2026).
- RFC 10024, *Post-Quantum Traditional Hybrid Key Agreement Mechanisms for TLS 1.3* (August 2026): `X25519MLKEM768` is the recommended group.
- European Commission and NIS Cooperation Group, *A Coordinated Implementation Roadmap for the Transition to Post-Quantum Cryptography* (June 2025).
- ENISA, *Post-Quantum Cryptography: Current state and quantum mitigation*; ENISA PQC webinar on Estonia's approach.
