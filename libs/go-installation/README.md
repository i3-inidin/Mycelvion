# go-installation

## Purpose

Knows the units of an installation and their connections from what each unit says about itself in its `unit.json` ([ADR-0043](../../docs/decisions/ADR-0043.md), [K18 LLD](../../docs/components/K18-keys-package-operations/lld-operations.md) 5.1), so that nobody writes them down a second time. Consumers: the [test stand](../../tools/stand/README.md), and [k18-installer](../../services/k18-installer/README.md), which prepares what the units need.

- `Load` reads the descriptions, the contracts that they name and the groups in the shipped rules of K03, and refuses a connection that no contract allows.
- `Installation` answers who provides a contract, who may use a program, who sends to a unit that takes requests without a contract of ours (`senders`), which streams of events are needed, and which contracts nobody provides yet.
- `Audiences` says for which components each unit needs access tokens. K02 gives tokens only by this list (`audiences` in `k02.configuration.v1`), so it has to be in the document of K02; [k18-installer](../../services/k18-installer/README.md) writes and compares it.
- `Configure` adds the documents with which a test installation configures the units (`tests/configuration.json`, [guideline 1.2](../../docs/guidelines/01-repository-structure.md)). A real installation has its own. A document that names a sender that is no unit is refused.

| Package | What it does |
|---|---|
| `installation` | The units and their connections |
| `databases` | Makes the databases of the units and their logins, where they are missing, says for each one whether it was made, is right or is different, and names those that no unit needs (K18 LLD part 5) |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.unit.v1` | 0.14 | read: what a unit says about itself |

All other contracts are read from the files that the services and libraries have generated.

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-installation`. The tests of `databases` start the PostgreSQL image of [go-store](../go-store/README.md) with Docker. One test reads the descriptions of the whole repository.

## Configuration

None.

## Operations

`Load` takes a directory with the paths of the repository: `services/*/unit*.json` with the `files/` beside them, `generated/*.json` below `services/` and `libs/`, and `contracts/k03-policies/default.cedar`.

`databases.Prepare` keeps the password of each login in `<directory>/<workload>/password`. It needs the connection of a superuser. It never changes or deletes a login, a database or a file; a login whose file is missing is an error. For a new login it takes a file only if it can have written it itself, and if the file belongs to the user of the program (`ErrFileUnfit`). Only one preparation works on a server at a time (`ErrAtWork`). `databases.Unneeded` names the logins and databases that no unit needs.

## Security notes

- `installation` reads files and connects to nobody. Whoever calls it makes sure that the files are those of the release.
- A field that the contract does not know, a connection that no contract allows and a contract that is missing are errors. Nothing is left out silently.
- Passwords have 256 bits from the operating system. Each is written once into a new file with rights for its owner only. PostgreSQL gets the verifier for SCRAM-SHA-256 (RFC 5803), made with `crypto/pbkdf2` and `crypto/hmac` of Go, so a password is in no statement and in no log of the server. The verifier can be in its log (K18 LLD part 5, 1). This is a registered exception (K18 LLD part 5, 4).
- A password goes only to a server that asks for it with SCRAM-SHA-256 (`ErrMethod`). Variables such as `PGREQUIREAUTH` and the service file of PostgreSQL change nothing.
- Only the login of a database may connect to it: `CONNECT` is taken from `PUBLIC`, and any other login that may connect makes the database `different`. Memberships in other roles, in both directions, make a login `different`.
- On Windows the rights of the directory protect the files, and nothing makes sure that the name of a new file is on the disk.
- No error and no item contains a password or a verifier.
