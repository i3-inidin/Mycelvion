# Instructions for coding agents

This file is the single source of instructions for every coding agent working in this repository (Claude Code, Codex, Copilot, Cursor, Gemini and others). Tool-specific files such as `CLAUDE.md` only point here. People follow the same rules.

## Read first

1. [Coding guideline](docs/guidelines/README.md): the binding rules. Read the chapters that touch your change before you write anything.
2. [High-level design](docs/01-high-level-design.md), section 6 (invariants I-01 to I-23).
3. The HLD and LLD of the component you change, in [`docs/components/`](docs/components/), and its contracts in [`contracts/`](contracts/).
4. [Glossary](docs/glossary.md): use its terms, never synonyms.

## Rules that are checked in every review

- **English only** in code, comments, documentation, commit messages and pull requests.
- **Size:** files target 300 lines or fewer, hard limit 500 (contracts: 1,000). Functions target 40 lines, hard limit 80. Split by responsibility before you reach the limit ([chapter 2](docs/guidelines/02-size-and-complexity.md)).
- **Structure:** put code where [chapter 1](docs/guidelines/01-repository-structure.md) says. Before creating a file, directory, pattern or helper, search for an existing one and follow it. No new top-level directory, language, framework or runtime dependency without an ADR.
- **Contract first (I-21):** change the contract in `contracts/` before or with the code, never after.
- **Documentation travels with the code:** if behaviour changes, update the LLD, the service README and the doc comments in the same pull request ([chapter 4](docs/guidelines/04-documentation-and-comments.md)).
- **Security:** follow [chapter 6](docs/guidelines/06-security.md). Cryptography is post-quantum safe by default and goes only through the approved libraries and the K18 key service ([chapter 7](docs/guidelines/07-post-quantum-cryptography.md)). Never write your own cryptography. Never commit secrets.
- **No fake success:** never write code that hides a failure by returning substitute, placeholder, sample or stale data, or by reporting success or "allow". Return the error instead. Operator-configured redundancy and honestly marked partial results are the only exceptions ([chapter 6.2](docs/guidelines/06-security.md)). Reviewers look for such code explicitly.
- **Never weaken a check** (tests, linters, limits, CI) to make a change pass. If a rule blocks you, stop and say so in the pull request.

## How to work

- Keep each change to one concern. Prefer several small pull requests over one large one.
- Run the checks of the component you changed and `tools/check-file-size.sh` before you report a change as done; for contracts and documents also `tools/check_contracts.py`, `tools/lint-contracts.sh` and, for K03 policies, `contracts/k03-policies/tests/run.sh`. Report honestly what passed and what did not.
- Commit messages follow [chapter 9](docs/guidelines/09-workflow-and-review.md). Commits written by an agent carry a `Co-Authored-By` trailer that names the agent.
- When the guideline and an existing file disagree, the guideline wins for new code; leave unrelated existing code alone and mention the gap in the pull request.
- When the guideline is silent or unclear, choose the option closest to existing code, and propose a guideline change in the pull request instead of inventing a new convention.

Details for agents: [chapter 8](docs/guidelines/08-coding-agents.md).
