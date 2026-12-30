# 8. Coding agents

Different coding agents bring different habits: one likes `utils/`, another writes 900-line files, a third invents its own error type. Without one shared instruction set, a repository built by several agents drifts into several repositories. This chapter keeps them on one schema.

## 8.1 One source of instructions

- [`AGENTS.md`](../../AGENTS.md) at the repository root is the **only** instruction file with content. It is the open, tool-neutral format that most coding agents read directly.
- Tool-specific files contain nothing but a pointer to it:
  - `CLAUDE.md` imports it with `@AGENTS.md` (Claude Code also reads `AGENTS.md` natively when no `CLAUDE.md` exists; the import keeps both cases identical).
  - Any other tool that needs its own file (for example `.github/copilot-instructions.md`, `GEMINI.md`, `.cursor/rules/`) gets a file that only says "Follow AGENTS.md" or imports it. Rules **MUST NOT** be copied into these files.
- A service **MAY** have its own `AGENTS.md` for facts that only apply there (build commands, test containers). It **MUST NOT** contradict the root file or this guideline.
- `AGENTS.md` stays short (under 100 lines): it summarises the rules agents most often break and links to the chapters. The guideline is the authority.

## 8.2 What every agent must do

1. **Read before writing:** `AGENTS.md`, the relevant chapters, the component's HLD and LLD and its contracts.
2. **Find the precedent:** search for an existing file, pattern or helper that does something similar and follow its shape. If two precedents disagree, follow the guideline and mention the conflict.
3. **Stay inside the plan:** no new top-level directory, language, framework, runtime dependency, contract or key purpose unless the task asks for it and an ADR or LLD covers it.
4. **Respect the limits** of chapter 2 while writing, not afterwards. Split a file when it reaches 300 lines.
5. **Keep documentation in step:** LLD, README, changelog and doc comments in the same change.
6. **Run the checks** (formatter, linter, type checker, tests, `tools/check-file-size.sh`) and report the result truthfully, including failures.
7. **Never weaken a guard:** do not disable a lint, skip a test, lower a limit, add an exception or widen a permission to get green. Stop and explain instead.
8. **Flag sensitive changes:** if a change touches authentication, authorisation, cryptography, tokens, the evidence chain or the action path, say so at the top of the pull request (chapter 6.6).
9. **No secrets, no real data** in prompts, code, tests or logs.

## 8.3 Pull requests by agents

- The description states the task, the design references (ADR, LLD section, invariants), what was changed, what was checked and what was not.
- Commits carry a `Co-Authored-By` trailer naming the agent and model, so that the history shows which agent wrote what.
- An agent's pull request is reviewed like a person's: the same checklist, no shortcuts.

## 8.4 Keeping agents aligned over time

- When review finds the same mistake from agents twice, the fix is a rule: first a tool check (preferred), otherwise one line in `AGENTS.md`.
- Scaffolding beats prose: a new Go service starts from [`tools/templates/go-service/`](../../tools/templates/go-service/) with `tools/new_service.py`, never from an empty directory. The result is a hull: its frame (identity, contracts, halts, evidence, events) is complete and stays; building the component adds handlers. Other languages get their template with their first service.
- Agent instructions are reviewed with each guideline change, so that they never lag behind.
