# Mycelvion coding guideline

| | |
|---|---|
| **Version** | 14 Dec 2026, 1.0 |
| **Decision** | [ADR-0018](../decisions/ADR-0018.md) |
| **Applies to** | Everyone who writes code, contracts or documentation in this repository: people and coding agents alike |

Mycelvion is built by many hands, in several languages (ADR-0001) and with help from different coding agents. This guideline keeps the result looking as if one careful team wrote it: small files, one structure, clear documentation, and cryptography that stays safe after large quantum computers exist.

## How to read the rules

The keywords **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT** and **MAY** are used as in RFC 2119 and RFC 8174. A MUST is checked in review and, where possible, by a tool. A SHOULD may be broken with a reason written next to the code or in the pull request.

## Chapters

| No. | Chapter | In one sentence |
|---|---|---|
| 1 | [Repository structure](01-repository-structure.md) | Where code, tests, contracts, deployment and docs live, and how a service is laid out inside |
| 2 | [Size and complexity](02-size-and-complexity.md) | Files at most 500 lines (target 300), functions at most 80 (target 40), and how to split |
| 3 | [Naming](03-naming.md) | One name per concept, taken from the glossary, in the casing of the language |
| 4 | [Documentation and comments](04-documentation-and-comments.md) | What every service, file and public item documents, and what a good comment says |
| 5 | [Languages and tools](05-languages-and-tools.md) | Formatter, linter, type checker and limits per language |
| 6 | [Security](06-security.md) | Secure-by-default rules for code, dependencies, secrets and releases |
| 7 | [Post-quantum cryptography](07-post-quantum-cryptography.md) | Algorithms, protocols, crypto agility and the transition plan |
| 8 | [Coding agents](08-coding-agents.md) | How agents are instructed so that they all produce the same structure |
| 9 | [Workflow and review](09-workflow-and-review.md) | Branches, commits, pull requests and the definition of done |

## Golden rules

1. **Follow what exists.** Before you create something, find the closest existing example and copy its shape.
2. **Small and single-purpose.** One file, one responsibility; one function, one task; one pull request, one concern.
3. **Contract first.** Every connection between components is a contract in `contracts/` before it is code (I-21).
4. **Docs as code.** Design, README and doc comments change in the same pull request as the behaviour.
5. **Secure and post-quantum safe by default.** Deny by default (I-05), no secrets in code, no cryptography outside the approved libraries and the K18 key service.
6. **Tools enforce, reviews judge.** Whatever a tool can check is checked in CI; reviews spend their time on design and meaning.

## Exceptions

An exception to a MUST needs a comment at the place of the exception that starts with `GUIDELINE-EXCEPTION:` and names the rule, the reason and, if temporary, the issue that removes it. Exceptions that affect a whole component go into its LLD under "Deviations". A rule that keeps needing exceptions is changed through an ADR, not ignored.

## Changing this guideline

Changes go through a pull request that updates the chapter and, for MUST rules, an ADR. `AGENTS.md` is updated in the same pull request whenever a rule it summarises changes, so that people and agents never read different versions.
