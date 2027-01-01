# go-contract

## Purpose

Makes the contracts executable (I-21, [ADR-0042](../../docs/decisions/ADR-0042.md)): finds the operation of a request, says who may call it, and checks requests, answers, events and evidence entries against their schemas. Consumers: `go-service` and every Go unit that provides or uses a contract.

The package `sample` makes small messages that match a contract, so that tests can call every operation and play every provider without anybody writing the messages. A schema it cannot fill is an error, never a message that does not match.

A `Form` checks a JSON text against a schema that belongs to a program and not to a contract, such as the form in which a model has to answer. `ReadForm` takes a schema that arrives while the program runs, such as one in the definition of a workflow or the parameters of a tool. It returns an error for a broken one, and for whatever leads out of its text.

## Contracts

The library reads what [`tools/contracts/generate.py`](../../tools/contracts/generate.py) writes from any contract. A unit lists its contracts in `contracts.txt` and embeds the generated files.

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers. The tests use the generated forms of two real contracts in `testdata/generated/`.

## Configuration

None.

## Operations

None.

## Security notes

- Requests with double member names or invalid Unicode are refused before any schema is applied, because two readers could understand them differently.
- A fault names fields, never values, so it may be logged and returned.
- Unknown fields are accepted only where the schema allows them; an answer that does not match is never used.
