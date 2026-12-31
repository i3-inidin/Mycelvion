# 2. Size and complexity

Small units can be read in one sitting, reviewed in one pass and understood by a person or an agent without losing the thread. Long files are where structure quietly decays.

## 2.1 Limits

| Unit | Target | Hard limit (MUST) | Checked by |
|---|---|---|---|
| Source file, test file, script | ≤ 300 lines | 500 lines | `tools/check-file-size.sh` in CI |
| Markdown document (HLD, LLD, README, ADR, guideline) | ≤ 300 lines | 500 lines | `tools/check-file-size.sh` in CI |
| Contract (OpenAPI, AsyncAPI, JSON Schema, Protobuf) | ≤ 500 lines | 1,000 lines | `tools/check-file-size.sh` in CI |
| Function or method | ≤ 40 lines | 80 lines | linter (chapter 5) |
| Parameters per function | ≤ 4 | 5; group the rest into a typed object | linter |
| Nesting depth | ≤ 3 | 4 | linter |
| Cyclomatic complexity per function | ≤ 10 | 15 | linter |
| Line length | ≤ 100 characters | 120 (prose in Markdown: no limit, one sentence per line is welcome) | formatter; for Go the linter `lll`, because `gofmt` does not break lines |

Lines are counted as physical lines, including comments and blank lines. Generated code (chapter 1.5), lock files and `LICENSE` are exempt.

Contracts have a higher limit because OpenAPI and AsyncAPI files describe a whole interface in one place and splitting them across `$ref` files makes tooling harder. A contract above 500 lines **SHOULD** move shared schemas to `contracts/common.yaml` or to a `<kNN>-<name>.schemas.yaml` next to it.

## 2.2 How to stay below the limits

- **Split by responsibility, never by position.** `rotation.rs` and `destruction.rs` are good splits; `keys_part2.rs` is not.
- Split when a file reaches the **target**, not when CI fails at the hard limit. A file at 450 lines needs a plan, not one more function.
- Signs that a file holds two responsibilities: two groups of imports that do not overlap, a section comment like `// --- storage ---`, or a test file that tests two unrelated things.
- Long functions are usually a sequence of steps. Give each step a named function; the outer function then reads like the steps in the LLD.
- Replace deep nesting with early returns and guard clauses.
- Long parameter lists become a typed request object, ideally the one the contract already defines.
- Large `match`/`switch` blocks over types become a table or a trait/interface implemented per case.

## 2.3 Documents

The same thinking applies to documents. A design that grows beyond 300 lines **SHOULD** be split into linked parts (for example `lld.md` plus `lld-data-model.md`). An LLD section that only lists fields repeats the contract; link the contract instead.

## 2.4 Existing files

Files that existed before this guideline and are above a hard limit are listed in `tools/size-exceptions.txt` with a reason. The list may only shrink. Any change that touches such a file **SHOULD** reduce it.
