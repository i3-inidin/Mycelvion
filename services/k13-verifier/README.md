# k13-verifier

## Purpose

Checks an audit package of the evidence chain without access to the installation that made it ([K13 LLD](../../docs/components/K13-evidence-chain/lld.md) 5.3). It is a command for auditors, for customers and for courts, not a unit of an installation: it has no certificate, opens no connection and asks nobody. It shares no code with `k13-acceptor`, which has written what it checks.

| Package | Task |
|---|---|
| `src/domain/verification` | The checks, and what a report says |
| `src/domain/auditpackage` | The lines of a package, and the leaf of an entry computed from what it says |
| `src/domain/contracts` | The form of a package, and which fields an entry of each type may have |
| `src/adapters/archive` | Reads the archive, line by line |
| `src/config` | The command line |
| `src/api` | The report for people |

Signatures, proofs and time stamps are checked by [go-checkpoint](../../libs/go-checkpoint/README.md), which K13 uses only where checkpoints are signed.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k13.audit-package.v1` | 0.1 | read |
| `k13.event-types.v1` | 0.73 | built in: the catalogue with which the fields of entries are checked |

## Run locally

```
go build -o k13-verifier ./src
./k13-verifier -keys keys.json -authorities authorities.pem package.zip
```

A package alone shows that it fits together. Who has made it and when, it cannot show by itself. For that name what you know from another source:

| Option | File | Where it comes from |
|---|---|---|
| `-keys` | Public keys of the installation for checkpoints, as JSON Web Key Set | The organisation itself, but not together with the package: from its web site, from a contract, or from an earlier audit |
| `-authorities` | Certificates (PEM) that count for time stamps | The trusted list of the EU, for the providers whose names the report shows |
| `-checkpoint` | A signed checkpoint the package has to lead to; may be named several times | An earlier package, or somebody who was given one |

The report names everything that is wrong, with its place, and everything that was not checked. For another program the result is a number:

| Returned | Meaning |
|---|---|
| 0 | Valid: every check was made, and nothing is wrong |
| 1 | Not valid: something is wrong with the package |
| 2 | Not started: the command line, a file it names or the archive cannot be read |
| 3 | Not completely checked: nothing is wrong so far, but something could not be checked, for example because no keys were named |

## Test

`go test ./...` in this directory; no container is needed. The tests run the whole program on packages of an installation that exists only there. They change the package, or let the installation itself write what it must not, and look for the sentence in the report.

## Configuration

None. Everything is on the command line.

## Operations

The program holds one line of a package in memory at a time, and about 150 bytes for each time stamp, so a package may be larger than the memory. It knows the types of entries of its own release. An entry of a newer type is not wrong for it, but not checked either; use the release of the installation or a newer one.

## Security notes

- A package is somebody else's file. Everything in it is limited: the length of a line, the form of every line by the contract, the length of the report. Only the file `package.jsonl` in the archive is read, and there may be only one.
- The keys in a package prove nothing about who has signed it. Without `-keys` the result is never "valid".
- A checkpoint needs a signature with Ed25519 and one with ML-DSA-65. No other algorithm counts, whatever the package says.
- Who has all keys of an installation can write a new history. What stands against it comes from outside: the time stamps, whose times cannot be older than the forgery, and checkpoints that others already have (`-checkpoint`).
- Whether a certificate for time stamps was revoked is not asked, because the program asks nobody.
- Entries can hold pseudonyms and encrypted personal parts. The report names the numbers of entries and never what they say.
