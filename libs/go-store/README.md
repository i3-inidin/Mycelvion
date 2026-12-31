# go-store

## Purpose

The way of a Go component to its own PostgreSQL database. Consumers: every Go service with a database, first `k13-acceptor`, `k14-halt`, `k02-token`, `k02-directory`, `k02-reconciler` and `k03-decision`.

| Package | What it does |
|---|---|
| `store` | Connection, schema and transactions |
| `outbox` | Messages that belong to a change and are sent after it: evidence entries and events, also one that leads to the next |
| `once` | A request with an `Idempotency-Key` is carried out one time; a repeat within 24 hours gets the first answer |
| `storetest` | A real PostgreSQL server in a container for tests |

A unit calls `store.Open` in its `Build` with its numbered SQL files. The start waits until the database answers, brings the schema to the version of the program, and refuses a schema that is newer than the program or was changed by hand. A library with tables of its own, such as [go-privacy](../go-privacy/README.md), gives its files as a `store.Part`; they run before those of the unit. While the database does not answer, the unit is not ready. A unit that goes on from memory opens it with `store.Dispensable` and stays ready; the health report has a notice then.

`Lend` is for the companion of a program that is not ours ([K18 LLD](../../docs/components/K18-keys-package-operations/lld-operations.md) 5.1). The program connects to it without a password and without TLS, and the companion signs in at the server with its own certificate and password. Every database that the program asks for is a schema in the one database of the unit, so a program with several of them needs nothing more. `Lend` keeps nothing in the database itself.

`Read` and `Write` run work in a transaction. Nothing is repeated: when the database fails, the caller gets the reason that the unit chose for it, by default `unavailable.provider`. `Last` adds work that is done when the unit ends, before the connections close.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `errors.reasons.v1` | 0.5 | `unavailable.provider`, `conflict.idempotency`, `internal.unexpected` |

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-store`. The tests start the PostgreSQL image pinned in `storetest` with Docker. A package that uses `storetest` runs its tests through `storetest.Main`, which removes the server afterwards.

## Configuration

Settings of a unit with a database, in addition to those of [go-service](../go-service/README.md):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_DATABASE_ADDRESS` | – | `host:port` of the server |
| `MYCELVION_<KNN>_DATABASE_NAME` | – | Database; every component has its own |
| `MYCELVION_<KNN>_DATABASE_USER` | – | Role that owns the schema |
| `MYCELVION_<KNN>_DATABASE_PASSWORD_FILE` | – | File with the password of the role |
| `MYCELVION_<KNN>_DATABASE_SERVER` | `k18-database` | Name in the certificate of the server |
| `MYCELVION_<KNN>_DATABASE_CONNECTIONS` | `10`, for a program `50` | Connections at a time, 1 to 200 |

The server needs `ssl_groups = X25519MLKEM768`, TLS 1.3, an ML-DSA-65 certificate of the installation, and access lines of the form `hostssl … scram-sha-256 clientcert=verify-ca`.

**How many connections the server has to allow:** at least the sum of `DATABASE_CONNECTIONS` over all instances of all units that use it, and what it keeps for its administrator in addition (`superuser_reserved_connections` and `reserved_connections`). With the defaults that is 10 for each instance of a unit and 50 for the companion of a program such as the engine of K07, which opens the connections of the program; a unit in Rust needs fewer. The standard of PostgreSQL, 100, is not enough for all units. If `max_connections` is smaller, nobody notices it until there is load: then the server refuses a unit with `53300`, "remaining connection slots are reserved", and the unit refuses its callers although nothing is broken.

A program with this library sets `tlsauth=pq` in the `godebug` block of its `go.mod`, which every service does (guideline 7.6). Without it Go 1.27 tells the server that it does not accept ML-DSA signatures in certificates, and OpenSSL refuses the connection with "no suitable signature algorithm". Go 1.28 no longer sends that statement.

## Operations

- Health condition `database`, or notice with `store.Dispensable`: the server answers. While it does not, the unit says that it waits for the server, by the name in its certificate.
- **A server that says nothing any more** does not keep anybody waiting for long; the caller gets the reason of the unit. Tests let a server vanish and hang:

  | What happened | A statement under way ends after | Whoever takes a connection has an answer after |
  |---|---|---|
  | The server has vanished: no power, or nobody can reach it | 3 to 4 s | 4 s |
  | The server hangs, and its machine still confirms everything | The time of its caller, or `statement_timeout` when the server goes on | 7 s, and 5 s when no connection is left from before |

  The kernel asks the machine of the server every second when nothing else is said, and ends a connection on which nothing was confirmed for 3 s. That needs Linux. A connection that has rested for a second must show within 2 s that the server lives; if it does not, all that rest are closed. A new one has 2 s until the machine answers, and 5 s in all. A dead connection gives its place back at once.
- What has no such limit: waiting for a free connection, because under load that is a queue, and a statement that takes long. If all connections are in use when a server hangs, those who wait for a place come after those who have one. A server that takes nothing of a statement for 3 s although there is more to send counts as gone.
- Each program instance changes the schema alone; others wait for it. The table `schema_version` says which steps ran.
- A program whose connection does not come about gets the code of PostgreSQL: `3D000` for a name that cannot be one of a schema, `53300` when all its connections are in use, `08006` when the server does not answer. The reason is in the log of the companion, and the last one also in its health report.
- A program cannot end a statement from another connection. When it leaves the connection of the statement, the server ends it within ten seconds.
- `Relay.Waiting` is a condition for units with an outbox: since when the oldest message waits, and why.
- The unit reports `database.connections` (in use, limit) and `outbox.age` to K15.

## Security notes

- TLS 1.3 with X25519MLKEM768 only, certificates of the installation on both sides. A server with another name is refused.
- A role signs in with certificate **and** password: certificates of the installation have an empty subject, and PostgreSQL maps only the subject to a role. The password is not bound to the TLS channel, because that binding is not defined for ML-DSA signatures (RFC 5929).
- Whoever reaches the address of `Lend` has the whole database of the program. The companion therefore opens it only in the network that it shares with the program.
- Settings that PostgreSQL clients read from their own variables do not decide where a unit connects.
- An error answer never carries text of the database; it stays in the log.
- A key of `once` belongs to the component, the person and the agent that sent it; nobody gets an answer meant for someone else. Answers are stored as they were sent, so an operation whose answer must not be kept in the clear does not use the package. When the data of a person is erased, `once.Erase` removes what is remembered of their requests.
