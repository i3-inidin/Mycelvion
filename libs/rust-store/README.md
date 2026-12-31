# rust-store

## Purpose

The way of a Rust component to its own PostgreSQL database, the counterpart of [`go-store`](../go-store/README.md). Consumers: K18 for its keys, K20 for used tokens.

| Part | What it does |
|---|---|
| `Database` | The database of a unit: waits for it at the start, keeps the schema current, runs statements, and watches whether the server answers |
| `Access`, `Session`, `SignIn` | Single connections, for work that needs one for itself, and the settings of a unit |
| `Step` | One numbered SQL file; the unit gives its files in their order |
| `Fault` | Why the database did not do it: `Away` can pass by itself, `Defect` needs somebody to act |
| `local_database` | A real PostgreSQL server in a container for tests; only with the feature `local-database` |

A unit calls `Database::start` in its build function with its settings, its steps and the reason that callers get while the database is away, such as `halted.journal`. The start waits until the database answers, brings the schema to the version of the program, and refuses a schema that is newer than the program or was changed by hand. While the database does not answer, the unit is not ready.

`query` and `execute` run one statement on a connection that all requests share. The server works on them one after the other, so they have to be short, and one statement is one transaction. Work that takes longer, or that needs several statements, opens a connection of its own with `Database::access`. Nothing is repeated: when an answer is lost, the caller gets `Fault::Away` and does not know whether the statement has changed something.

Events that belong to a change are in [rust-events](../rust-events/README.md). Not here, because no Rust component needs them: answers kept for repeated requests (`once` in Go), and tables of a library.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `errors.reasons.v1` | 0.5 | `internal.unexpected` for a defect; the unit names the reason for an outage |

## Run locally

Not a program.

## Test

`cargo test --all-features` in this directory. The tests start the PostgreSQL image pinned in `local_database` with Docker; it ends with the process of the tests. A service switches on the feature `local-database` in its `dev-dependencies` and calls `LocalDatabase::new`, which gives every test a database of its own.

## Configuration

Settings of a unit with a database, in addition to those of [rust-service](../rust-service/README.md):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_DATABASE_ADDRESS` | – | `host:port` of the server |
| `MYCELVION_<KNN>_DATABASE_NAME` | – | Database; every component has its own |
| `MYCELVION_<KNN>_DATABASE_USER` | – | Role that owns the schema |
| `MYCELVION_<KNN>_DATABASE_PASSWORD_FILE` | – | File with the password of the role |
| `MYCELVION_<KNN>_DATABASE_SERVER` | `k18-database` | Name in the certificate of the server |

The server has the settings that [`go-store`](../go-store/README.md) names.

## Operations

- Health condition `database`: the server has answered within the last seconds, or why not. While it does not, the unit says that it waits for the server, by the name in its certificate. Each change stands in the log.
- **A server that says nothing any more** does not keep anybody waiting for long; the caller gets the reason of the unit:

  | What happened | A statement under way ends after | A new connection fails after |
  |---|---|---|
  | The server has vanished: no power, or nobody can reach it | 3 to 4 s | 2 s |
  | The server hangs, and its machine still confirms everything | 5 s | 5 s |

  The kernel asks the machine of the server every second when nothing else is said, and ends a connection on which nothing was confirmed for 3 s. That needs Linux. A step of the schema has 35 s, because the server itself ends a statement after 30 s. While the shared connection hangs, it stays in use until the next sign of life has failed, for up to 10 s.
- A statement that takes longer than 5 seconds counts as lost. After a failed attempt to connect, nobody tries again for a second.
- Connections are replaced after an hour. The server ends a connection whose unit is gone within a minute, because it can hold a lock.
- Each program instance changes the schema alone; others wait for it. The table `schema_version` says which steps ran; it is the same as in Go.
- A unit has a fixed number of connections, so nothing waits for a free one and `database.connections` is not reported.

## Security notes

- TLS 1.3 with X25519MLKEM768 only, certificates of the installation on both sides. A server with another name is refused.
- A role signs in with certificate **and** password: certificates of the installation have an empty subject, and PostgreSQL maps only the subject to a role. The password is not bound to the TLS channel, because that binding is not defined for ML-DSA signatures (RFC 5929).
- Values reach a statement only as parameters with their types.
- An error answer never carries text of the database; it stays in the log.
