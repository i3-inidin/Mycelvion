# TypeScript

The compiler, the linter and the formatter of every TypeScript unit ([guideline 5.3](../../docs/guidelines/05-languages-and-tools.md)), in one place and in one version. A unit has only its own dependencies in its `package.json`.

| File | What it says |
|---|---|
| `package.json`, `pnpm-lock.yaml` | The versions of the tools ([ADR-0041](../../docs/decisions/ADR-0041.md) says what each is for) |
| `tsconfig.base.json` | The settings of the compiler; the `tsconfig.json` of every unit extends it |
| `eslint.config.js` | The lint rules with the limits of guideline 2 |
| `documentation.ts` | Rules of our own: a header in every file, a doc comment on everything exported, the length of a line |
| `tests/` | One faulty file for every rule: linter and compiler have to refuse it |

Prettier takes its settings from [`.editorconfig`](../../.editorconfig).

`tools/ci/check-typescript.sh <unit>` runs all checks of a unit, also of this one. It needs the Node.js of `.nvmrc` and the `pnpm` of `.github/workflows/units.yml`.

## A new unit

1. `package.json` with `"type": "module"`, `"private": true` and exact versions; a library of ours is `"link:../../libs/<name>"`.
2. `tsconfig.json` that extends `tsconfig.base.json` and names what the code runs in: nothing for code that has to run everywhere, `"types": ["node"]` for Node.js, `"lib": ["es2025", "dom"]` for a browser. `tests/` has its own with `"types": ["node"]`.
3. Tests with `node:test` in `tests/`, named `<subject>.test.ts`.

CI makes `pnpm-lock.yaml` and offers it as a patch.
