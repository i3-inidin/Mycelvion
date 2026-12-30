# 9. Workflow and review

## 9.1 Branches

- `main` is always releasable and protected: changes arrive only through reviewed pull requests with green CI.
- Branch names: `<type>/<short-topic>`, for example `feat/k18-rotation`, `fix/k13-checkpoint-order`, `docs/k09-lld`. Agent platforms may use their own prefix.
- Branches live for days, not weeks. Large work is split into stacked pull requests.

## 9.2 Commits

- Messages follow **Conventional Commits**: `<type>(<scope>): <summary>`, scope is the component (`k18`) or area (`contracts`, `docs`, `ci`). Types: `feat`, `fix`, `docs`, `refactor`, `test`, `perf`, `build`, `ci`, `chore`, `security`.
- The summary is imperative, at most 72 characters, in English. The body says why.
- A breaking contract change is marked with `!` and a `BREAKING CHANGE:` footer, and gets a new version: the next minor one while the contract is a draft below 1.0, a new major one after that (interface catalogue section 2). CI compares every contract with the base.
- One logical change per commit; formatting-only changes in a separate commit.

## 9.3 Pull requests

- One concern per pull request. As a guide: under 400 changed lines of hand-written code, excluding generated code and contracts.
- The description follows the [pull request template](../../.github/pull_request_template.md).
- The author answers every review comment, either with a change or with a reason.

## 9.4 Definition of done

A change is done when:

- [ ] it implements the contract and design it references, and both are up to date;
- [ ] formatter, linter, type checker and tests pass in CI, including `tools/check-file-size.sh`;
- [ ] new behaviour has tests, a fixed bug has a regression test;
- [ ] public items have doc comments, the service README and changelog are updated;
- [ ] no secrets, no personal data, no TODO without an issue;
- [ ] cryptography follows chapter 7 and goes only through K18 or approved libraries;
- [ ] sensitive changes have a second reviewer (chapter 6.6).
