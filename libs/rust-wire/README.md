# rust-wire

## Purpose

The Rust form of the common contract types ([`contracts/common.yaml`](../../contracts/common.yaml), [interface catalogue](../../docs/02-interface-catalog.md) 4): identifiers, hashes, key references, areas, pseudonyms and time stamps, and JSON that two parties never read or hash differently. It is the counterpart of [`go-wire`](../go-wire/README.md). Consumers: every Rust library and K18.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` | 0.4 | implemented types |
| `k02.access-token.v1` | 0.3 | form of pseudonyms |

## Run locally

Not a program.

## Test

`cargo test` in this directory; no containers.

## Configuration

None.

## Operations

None.

## Security notes

- Reading refuses malformed values, so later code need not check them again.
- `read` refuses a member name that occurs twice; two parties must never see different values in one text.
- `canonical` writes a number as ECMAScript does (RFC 8785). One of 2^53 or more is an error, because not every reader keeps its value.
- Error texts never quote a value.
