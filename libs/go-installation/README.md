# go-installation

## Purpose

Knows the units of an installation and their connections from what each unit says about itself in its `unit.json` ([ADR-0043](../../docs/decisions/ADR-0043.md), [K18 LLD](../../docs/components/K18-keys-package-operations/lld-operations.md) 5.1), so that nobody writes them down a second time. Consumers: the [test stand](../../tools/stand/README.md); [k18-installer](../../services/k18-installer/README.md) follows, to prepare what the units need.

- `Load` reads the descriptions, the contracts that they name and the groups in the shipped rules of K03, and refuses a connection that no contract allows.
- `Installation` answers who provides a contract, who may use a program, who sends to a unit that takes requests without a contract of ours (`senders`), which streams of events are needed, and which contracts nobody provides yet.
- `Configure` adds the documents with which a test installation configures the units (`tests/configuration.json`, [guideline 1.2](../../docs/guidelines/01-repository-structure.md)). A real installation has its own. A document that names a sender that is no unit is refused.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.unit.v1` | 0.14 | read: what a unit says about itself |

All other contracts are read from the files that the services and libraries have generated.

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-installation`; no containers. One test reads the descriptions of the whole repository.

## Configuration

None.

## Operations

`Load` takes a directory with the paths of the repository: `services/*/unit*.json` with the `files/` beside them, `generated/*.json` below `services/` and `libs/`, and `contracts/k03-policies/default.cedar`.

## Security notes

- The library reads files and connects to nobody. Whoever calls it makes sure that the files are those of the release.
- A field that the contract does not know, a connection that no contract allows and a contract that is missing are errors. Nothing is left out silently.
