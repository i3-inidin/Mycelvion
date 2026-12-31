# rust-contract

## Purpose

Makes the contracts in `contracts/` executable for Rust ([I-21](../../docs/01-high-level-design.md), [ADR-0042](../../docs/decisions/ADR-0042.md)): which operation a request is for, who may call it, whether requests, answers, events of a stream and entries of the evidence chain match their schemas, and errors with their chain back to the origin. It is the counterpart of [`go-contract`](../go-contract/README.md) and [`go-problem`](../go-problem/README.md). Consumers: `rust-service`, K18, K20.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` (`Problem`) | 0.4 | used |
| `errors.catalogue.v1` | 0.2 | format of the catalogues this library reads |

It reads the files that `tools/contracts/generate.py` writes, so nothing is maintained by hand. A unit names its files in `contracts.txt`.

## Run locally

Not a program.

## Test

`cargo test` in this directory. The tests use real contracts from `contracts/`.

## Configuration

None.

## Operations

`with_causes` gives the text of an error for the log: every code on the way back and the exact cause. `lacking` finds the component whose failure an error tells, for the health of a unit (`Problem::with_provider`). Neither the cause nor the name of that component travels to the caller.

## Security notes

- Faults name fields and never their values, so they may go to the log and to the caller.
- A JSON text with a double member name is refused, because two readers could understand it differently.
- An operation without a declared caller class makes the contract unusable; it is never open by omission.
- Not supported yet, and refused instead of ignored: bodies that are forms. Contracts for events (AsyncAPI) and the personal fields of evidence are not read yet.
