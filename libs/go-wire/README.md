# go-wire

## Purpose

The Go form of the common contract types ([`contracts/common.yaml`](../../contracts/common.yaml), [interface catalogue](../../docs/02-interface-catalog.md) 4): identifiers, time stamps, durations, hashes, key and evidence references, pseudonyms, and the canonical JSON form (RFC 8785) over which hashes are computed. A value of one of these types is always well-formed. Consumers: every Go library and service.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `common.yaml` | 0.4 | implemented types |
| `k02.access-token.v1` | 0.3 | form of pseudonyms |

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers.

## Configuration

None.

## Operations

None.

## Security notes

- Decoding refuses malformed values, so later code need not check them again.
- `Canonical` refuses duplicate names and invalid Unicode instead of repairing them; two parties must never hash different readings of one text.
- Error texts quote at most the first characters of a value and never a pseudonym.
