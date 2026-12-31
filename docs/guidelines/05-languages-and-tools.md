# 5. Languages and tools

Each component chooses its language in its LLD (ADR-0001). For every language in use, this chapter fixes one formatter, one linter configuration and one type checker, so that code looks the same whoever wrote it. A new language **MUST** get a section here, through an ADR, before its first line of code.

The formatter decides layout; nobody argues about it in review. Linter and type checker run in CI with warnings treated as errors. The limits from chapter 2 are configured in each linter.

## 5.1 Rust (K18 facade and other security-critical units)

- Edition: latest stable; toolchain pinned in `rust-toolchain.toml`.
- Format: `rustfmt` with default settings, `max_width = 100`.
- Lint: `cargo clippy --all-targets -- -D warnings -W clippy::pedantic`; `clippy.toml`: `too-many-lines-threshold = 80`, `too-many-arguments-threshold = 5`, `cognitive-complexity-threshold = 15`.
- `#![forbid(unsafe_code)]` in every crate; an exception needs an ADR and a `// SAFETY:` comment on each block.
- No `unwrap()` or `expect()` outside tests and `main`; errors are typed (`thiserror`) and mapped to RFC 9457 at the API layer.
- Supply chain: `cargo deny check` (licences compatible with AGPL-3.0, advisories, bans, sources) and `cargo audit`.
- Cryptography: `rustls` and `aws-lc-rs` only (chapter 7).

## 5.2 Python

- Version: the oldest CPython still in bugfix support or newer; pinned in `pyproject.toml`.
- Packaging and lock: `uv` with `uv.lock`.
- Format and lint: `ruff format` and `ruff check` with rule sets `E, F, I, N, UP, B, S, C90, PL, D`; `max-complexity = 10`, `max-args = 5`, `max-statements = 40`, pydocstyle convention `google`.
- Types: `mypy --strict` (or `pyright` in strict mode); every public function fully annotated.
- Supply chain: `pip-audit` on the lock file.

## 5.3 TypeScript (web interface and connectors)

- Runtime: the active LTS of Node.js, pinned in `.nvmrc`; it runs the source without a build. Package manager: `pnpm` with lock file.
- Code for the browser is made into one script with `esbuild`, by a script in `build/` of its unit. It has no inline script or style and loads nothing from another address (K01 LLD 2.1).
- The compiler, the linter and the formatter are the same for every unit, with their settings in [`tools/typescript`](../../tools/typescript/README.md).
- `tsconfig`: `strict: true`, `noUncheckedIndexedAccess: true`, `exactOptionalPropertyTypes: true`.
- Format: Prettier, `printWidth: 100` (from `.editorconfig`).
- Lint: ESLint with `typescript-eslint` strict type-checked; `max-lines: 500`, `max-lines-per-function: 80`, `max-depth: 4`, `max-params: 5`, `complexity: 15`; no `any`.
- Tests: `node --test`, in `tests/`. Whatever a person sees in a browser is also tested in one, with `playwright-core` and the Chrome pinned in CI. Each of these tests lets `axe-core` look at every state that it reaches, in light and dark colours, in a wide window and at 400 % (WCAG 2.2 AA).
- Supply chain: `pnpm audit`; the licences and known vulnerabilities of all packages in the lock file (chapter 6.4); no install scripts from dependencies unless allowed in `pnpm-workspace.yaml` (`allowBuilds`).
- Allowed packages: what the language, the browser and Node.js have first, then the list in [ADR-0041](../decisions/ADR-0041.md).

## 5.4 Go

- Version: one of the two supported Go releases; pinned in `go.mod`.
- Format: `gofmt` and `goimports`.
- Lint: `golangci-lint` with `govet`, `staticcheck`, `errcheck`, `gosec`, `revive`, `funlen` (80 lines), `gocyclo` (15), `nestif` (4); the configuration for every module is [`.golangci.yml`](../../.golangci.yml).
- Supply chain: `govulncheck`; the licences and known vulnerabilities of all modules in the lock file (chapter 6.4).
- Allowed modules: the standard library first, then the list in [ADR-0041](../decisions/ADR-0041.md).
- A library's package sits in the root of its module (`libs/go-problem` is imported as `.../libs/go-problem`); a service keeps the `src/` skeleton of chapter 1.2.

## 5.5 Contracts and documents

- OpenAPI and AsyncAPI: linted with Spectral using the repository ruleset [`.spectral.yaml`](../../.spectral.yaml) (`tools/lint-contracts.sh`; errors fail CI); Protobuf with `buf lint`.
- All contracts: `tools/check_contracts.py` parses every file, validates JSON Schemas, resolves every `$ref` and Markdown link, refuses patterns that not every language can check, and checks the component and ADR indexes; the K03 policy cases run with `contracts/k03-policies/tests/run.sh`. `tools/contracts/declarations.py` checks that every contract names its identifier, version and consumers and how the callers of every operation prove who they are (ADR-0038). CI runs all of them (`.github/workflows/contracts.yml`).
- A change to a contract is compared with the `main` that the pull request is merged into: `tools/contracts/check-compatibility.sh <commit>` lists what breaks (`oasdiff`, `buf breaking` and a comparison of our own for events, documents and catalogues) and fails when the version does not say so ([interface catalogue](../02-interface-catalog.md), section 2).
- The versions of evidence types are also compared with those of the last release: `tools/contracts/released.py` keeps the file of the earlier ones, and with `--check <commit>` it says what an update or a rollback would break and what the file has lost since that commit ([K13 LLD 2.2](../components/K13-evidence-chain/lld.md)).
- Markdown: `markdownlint` with default rules except line length.
- Shell scripts: `shellcheck`; `set -euo pipefail` at the top.

## 5.6 Checks in CI

- `.github/workflows/units.yml` checks every service, library and tool a change touches, and everything that depends on it; `tools/ci/changed_units.py` works out the list. A change to a toolchain, a lint rule or CI itself runs all of them. A change to a `README.md` or a `CHANGELOG.md` alone runs none, because no unit is built from them. What a pull request changes is the difference from the `main` it is merged into for the check (`tools/ci/base.sh`), so what others merged in the meantime does not count.
- Units share jobs, because GitHub runs only a few jobs at a time for the whole repository: `changed_units.py` opens another job only when the checks of one would take longer than about five minutes. A job checks its units one after the other, goes on when one fails, and ends with the result and the time of each.
- A change to a contract, a library, the trust kernel, a `unit.json` or CI also runs the whole platform: `tools/stand` starts all units from their images and checks how they work together ([ADR-0043](../decisions/ADR-0043.md)). A change inside any other service runs only that service.
- When a component is finished, the whole platform is accepted: `.github/workflows/acceptance.yml` runs every check of `tools/stand`, also those that take long, such as what happens while parts of the platform are away. It runs for the newest commit on `main`, one run after the other, for a pull request with the label `acceptance`, and by hand. A pull request that finishes a component, or changes how a unit behaves when something it needs is missing, carries the label.
- When a change touches a lock file, an action, a base image or a pinned program, `units.yml` also calls `.github/workflows/supply-chain.yml` (chapter 6.4). `units result` stands for all of it.
- `units result` runs only when a job of the workflow failed or ran out of time, and then it fails. Otherwise GitHub shows it as skipped, which counts as passed for branch protection. So a job that is not in its `needs` could fail without anybody noticing; a test in `tools/ci/tests` makes sure that all of them are there.
- `check-go.sh`, `check-rust.sh` and `check-typescript.sh <directory>` in `tools/ci/` run all checks of one unit and report every failure at once; `tools/ci/check-units.sh go|rust|typescript <directory>...` does it for several. When a formatter or a lock file tool would change files, CI offers the difference as the artifact `fixes-…`; `git apply fixes.patch` takes it over.
- Shell scripts, secrets and commit messages are checked for the whole repository (`.github/workflows/guidelines.yml`).

## 5.7 Tests

- Every bug fix comes with a test that fails without it.
- Test names describe behaviour: `rejects_token_after_nonce_consumed`.
- Contract tests (`tests/contract/`) run against the contract file in `contracts/`, not against a copy.
- Tests use no real secrets and no production data; test keys are generated per run.
- Coverage is measured and shown, not used as a target. Security-critical paths (K02, K03, K11, K13, K18, K19) **SHOULD** also have property-based or fuzz tests.
