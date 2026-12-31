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
- **No fake success.** Code **MUST NOT** pretend that a failed step succeeded. When a read, call, check or validation fails, the code **MUST NOT** substitute invented, placeholder, hard-coded, sample or stale data, return an empty or partial result as if it were complete, record a positive outcome, or turn an unknown into "allow" or "ok". It returns its error (interface catalogue 5), and the caller handles that error. Only two things are not fake success, and both are declared in the contract and visible in the evidence:
  - **configured redundancy:** an alternative that the operator has explicitly configured for a dependency outside the platform, for example a second model provider in K10's routing rules (K10 LLD 3.3). Without that configuration there is no alternative route;
  - **an honestly marked partial result:** the result says which part could not be confirmed, for example K09's `partial` status when a source's live confirmation cannot be reached (K09 LLD 4.2).

  Test doubles and sample data live only in `tests/` and **MUST NOT** be reachable in a production build. Reviewers search for fake success explicitly.
- **No dynamic code.** No `eval`, no deserialisation of untrusted data into arbitrary types, no shell commands built from input, no SQL built by string concatenation.
- **Bounded everything.** Every request has a size limit, every call a timeout, every queue a maximum length, every retry a budget.

## 6.3 Secrets and personal data

- Secrets **MUST NOT** be committed, logged, put in environment files in the repository or baked into images. CI runs a secret scanner (for example `gitleaks`) on every pull request.
- Keys live only in the K18 key service; services hold key references (`KeyRef`), never key material.
- Personal data is processed only as the LLD and the data class allow (GDPR art. 5 and 25: data minimisation, privacy by design). Learning never touches content read (I-10) or people (I-12).
- Test fixtures use synthetic data only.

## 6.4 Dependencies and supply chain

- Every dependency is pinned through a lock file, has a licence compatible with AGPL-3.0 (ADR-0011) and is checked for known vulnerabilities in CI.
- `tools/supply-chain` looks at everything that comes from others: lock files, actions, base images and the programs that are not ours. For each it writes a bill of materials (CycloneDX), looks for known vulnerabilities and compares the licences with one list for all languages, `licenses.allow` in [`tools/rust/deny.toml`](../../tools/rust/deny.toml). A single package with another licence needs an entry that names it, and ADR-0041 says why it may stay. A pull request looks at what it changes; once a week everything on `main` is built and looked at again.
- A known vulnerability **MUST** go before the change is merged when a version without it exists and it is rated high, critical or not rated yet, and always when it is known to be exploited. Every other finding is listed in the summary of the run. An entry in [`exceptions.toml`](../../tools/supply-chain/exceptions.toml) lets a finding through for at most 90 days and says why nobody can use it against us.
- A program that does not say what it is made of **MUST NOT** pass unseen, because nobody can look for its faults. The scan fails for every program file of an image that belongs to no package it knows. Then [`sources.toml`](../../tools/supply-chain/sources.toml) names the lock file of the source, or an entry in `exceptions.toml` accepts the file for a time. Rust programs of ours carry the list of their crates (`cargo auditable`).
- A new runtime dependency is named and justified in the pull request. Prefer the standard library and dependencies already in use.
- Container images are built from pinned, minimal base images (distroless or equivalent), are rebuilt at least weekly and are scanned. A pinned image changes only when somebody raises its digest; the weekly run lists the pins for which a newer build exists.
- Every release produces an SBOM (CycloneDX) and a cryptography bill of materials (CBOM, chapter 7.6), and its artefacts are signed. The target is SLSA build level 3. CI keeps the bill of materials and a statement of origin (SLSA provenance) of every image it looks at; the statement is not signed, because the signature belongs to the release and its key is never in CI (K18 LLD 5.2).
- CI actions are pinned to a commit hash, and workflows run with the minimal `permissions`.

## 6.5 Vulnerabilities and incidents

- Vulnerabilities are reported privately as described in `SECURITY.md` (to be added before the first release) and fixed with priority by severity (CVSS).
- The package (ADR-0002) is a product with digital elements in the sense of the EU **Cyber Resilience Act**: actively exploited vulnerabilities and severe incidents are reportable from 11 September 2026; the remaining obligations apply from 11 December 2027. Security updates are shipped separately from feature updates where possible.
- Customers operating Mycelvion may be subject to **NIS2** (in Estonia transposed through the Cybersecurity Act, *küberturvalisuse seadus*). Logs, evidence and export formats **SHOULD** support their reporting duties.

## 6.6 Review

A pull request that touches authentication, authorisation, cryptography, the evidence chain, tokens or the action path needs a second reviewer who checks it against this chapter and chapter 7. Coding agents **MUST** flag such changes in the pull request description (chapter 8).

[`.github/CODEOWNERS`](../../.github/CODEOWNERS) names the paths, and GitHub asks their owners for a review. It never asks the author of a pull request, so the rule needs a second person with write access.
