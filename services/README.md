# Services

One directory per deployable unit, `services/<kNN>-<unit>/`, with the skeleton of [guideline 1.2](../docs/guidelines/01-repository-structure.md). The unit names come from the low-level design of each component in [`docs/components/`](../docs/components/).

- A new Go service starts as a hull: `tools/new_service.py <kNN>-<unit> --help`.
- A service talks to other services only through the contracts in [`contracts/`](../contracts/) and never imports another service's code.
- Code that two services need lives in [`libs/`](../libs/).
- CI builds and tests only the units a change touches: `tools/ci/check-go.sh services/<unit>` or `tools/ci/check-rust.sh services/<unit>`.
