# ts-contract

## Purpose

Makes the contracts executable for TypeScript (I-21), as [`go-contract`](../go-contract/README.md) and the client of [`go-service`](../go-service/README.md) do it for Go: a client that sends only what the contract allows and hands on only answers and events that follow it. Consumers: `k01-web`, which calls K01 from the browser, and `k01-teams`, which calls K02 and K05.

| Part | What it does |
|---|---|
| `Contract` | Reads the JSON of a contract, finds its operations and checks values against its schemas |
| `Client` | Calls the operations: `call` returns one answer, `stream` the events of an answer as they come. `address` is for the pages that a browser opens by itself |
| `Failure` | Why an operation has no result: `refused` with the problem of the provider, `unreachable`, or `bad_answer`; always with the run that the provider has named |

It uses only what both a browser and Node.js have, and [`ts-problem`](../ts-problem/README.md) for the errors.

## Contracts

The library reads what [`tools/contracts/generate.py`](../../tools/contracts/generate.py) writes from any OpenAPI contract. A unit names two files for each one in its `contracts.txt`: the JSON for the checks, and the types of the operations for the compiler.

```text
contracts/k01-web.openapi.yaml -> src/adapters/k01/generated/k01.web.v1.json
contracts/k01-web.openapi.yaml -> src/adapters/k01/generated/k01.web.v1.ts
```

```ts
const client = new Client<Operations>(Contract.load("k01.web.v1", generated), options);
const { body } = await client.call("getSession", {});
```

## Run locally

Not a program.

## Test

`tools/ci/check-typescript.sh libs/ts-contract` runs every check; `node --test` in this directory runs only the tests. They call a small server over the network; its contract, `tests/shelf.openapi.yaml`, exists only for them.

## Configuration

None. Whoever creates a client says how long an answer may take and how long a stream may be silent.

## Operations

None. The `message` of a failure is for logs and names the operation and the exact cause.

## Security notes

- What does not follow the contract is an error, never a result: an answer with another status, type or form, and a stream that ends before its last event. The compiler and the check at run time read the same contract.
- Nothing is sent twice, and no answer comes from a cache.
- The library has rules of its own for the keywords that our contracts use. The usual packages for JSON Schema make code at run time, which the content security policy of our pages forbids, or bring along much that no contract needs. A keyword without a rule stops the program when it loads the contract, so that no rule is left out in silence.
- A fault names the place and the rule, never the value, so it may be logged. Values in a path are encoded, and `.` and `..` are refused, because they would lead to another operation.
