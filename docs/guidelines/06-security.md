# 6. Security

Mycelvion decides who may act for whom, holds an organisation's knowledge and executes actions in its systems. Every line of code is security-relevant. This chapter holds the general rules; cryptography is in [chapter 7](07-post-quantum-cryptography.md).

## 6.1 Baseline

- Code **MUST** meet **OWASP ASVS 5.0 level 2**. The components that decide, sign or act (K02, K03, K11, K13, K14, K18, K19, K20) **MUST** meet **level 3**.
- The invariants of the HLD are security requirements. Code that enforces one names it (`I-05: deny beats allow`).
- Every LLD contains a threat model (STRIDE per data flow, or equivalent) and the risks table; a change that adds a data flow or a trust boundary updates it.

## 6.2 Secure by default

- **Deny by default (I-05).** Missing identity, purpose, run or contract version means rejection, not a fallback.
- **Validate at the boundary.** Every input from outside the process is validated against the contract schema before it reaches `domain/`. Unknown fields are ignored, not passed on.
- **Least privilege.** A service gets only the K18 key purposes, store permissions and network paths its LLD lists. Containers run as non-root with a read-only root file system and no added capabilities.
- **Fail closed.** If a check cannot be made (store unreachable, evidence chain down, clock unreliable), the operation stops (I-03).
- **No dynamic code.** No `eval`, no deserialisation of untrusted data into arbitrary types, no shell commands built from input, no SQL built by string concatenation.
- **Bounded everything.** Every request has a size limit, every call a timeout, every queue a maximum length, every retry a budget.

## 6.3 Secrets and personal data

- Secrets **MUST NOT** be committed, logged, put in environment files in the repository or baked into images. CI runs a secret scanner (for example `gitleaks`) on every pull request.
- Keys live only in the K18 key service; services hold key references (`KeyRef`), never key material.
- Personal data is processed only as the LLD and the data class allow (GDPR art. 5 and 25: data minimisation, privacy by design). Learning never touches content read (I-10) or people (I-12).
- Test fixtures use synthetic data only.

## 6.4 Dependencies and supply chain

- Every dependency is pinned through a lock file, has a licence compatible with AGPL-3.0 (ADR-0011) and is checked for known vulnerabilities in CI.
- A new runtime dependency is named and justified in the pull request. Prefer the standard library and dependencies already in use.
- Container images are built from pinned, minimal base images (distroless or equivalent), are rebuilt at least weekly and are scanned.
- Every release produces an SBOM (CycloneDX) and a cryptography bill of materials (CBOM, chapter 7.6), and its artefacts are signed. The target is SLSA build level 3.
- CI actions are pinned to a commit hash, and workflows run with the minimal `permissions`.

## 6.5 Vulnerabilities and incidents

- Vulnerabilities are reported privately as described in `SECURITY.md` (to be added before the first release) and fixed with priority by severity (CVSS).
- The package (ADR-0002) is a product with digital elements in the sense of the EU **Cyber Resilience Act**: actively exploited vulnerabilities and severe incidents are reportable from 11 September 2026; the remaining obligations apply from 11 December 2027. Security updates are shipped separately from feature updates where possible.
- Customers operating Mycelvion may be subject to **NIS2** (in Estonia transposed through the Cybersecurity Act, *küberturvalisuse seadus*). Logs, evidence and export formats **SHOULD** support their reporting duties.

## 6.6 Review

A pull request that touches authentication, authorisation, cryptography, the evidence chain, tokens or the action path needs a second reviewer who checks it against this chapter and chapter 7. Coding agents **MUST** flag such changes in the pull request description (chapter 8).
