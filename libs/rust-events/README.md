# rust-events

## Purpose

Sends the events of a Rust component to the event transport of its installation ([ADR-0036](../../docs/decisions/ADR-0036.md)), the counterpart of [`go-events`](../go-events/README.md) for units that publish and do not follow. Consumers: K18 for changes of keys, K20 for blocks.

| Part | What it does |
|---|---|
| `TABLE` | The table `outbox`, in which events wait. A unit gives it to its database ([rust-store](../rust-store/README.md)) as one of its steps |
| `Outbox` | Sends what is in the table, in its order and at least once |
| `local_transport` | A real NATS server in a container for tests; only with the feature `local-transport` |

A unit writes an event into the table in the same statement as the change that the event is about: a new identifier, the name of the event as in the contract, the time and the data as JSON. So an event exists exactly when its change does. `Outbox::new` reads the settings and the contract in the build function, `Outbox::start` sends as long as the unit runs.

An event leaves the table when the stream of the component has confirmed that it is stored. If the confirmation is lost, or two instances of a unit send at the same moment, the event is sent again and the transport keeps the first one. An event that cannot be sent holds up the later ones, because consumers rely on the order.

Nothing relies on events for proof or for a halt: evidence is written with K13's contract, and the halt state is read with K14's.

The library speaks the part of the NATS protocol that it needs by itself; [ADR-0041](../../docs/decisions/ADR-0041.md), point 4, says why.

## Contracts

Every event is checked against the contract of its component before it is sent. Names, subjects and forms come from the `kNN.events.v1` contracts.

## Run locally

Not a program.

## Test

`cargo test --all-features` in this directory. The tests start the NATS image pinned in `local_transport` and a PostgreSQL server with Docker. A service switches on the feature `local-transport` in its `dev-dependencies`; `LocalTransport` starts a server with the rights of one workload, creates its stream, and returns what is stored.

## Configuration

Settings of a unit with events, in addition to those of [rust-service](../rust-service/README.md) and [rust-store](../rust-store/README.md):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_EVENTS_ADDRESS` | – | `host:port` of the server |
| `MYCELVION_<KNN>_EVENTS_SERVER` | `k18-nats` | Name in the certificate of the server |

## Operations

- A unit starts and works without the transport. As long as an event waits because it could not be sent, the health report has the notice `events` with its name, since when it waits, and why. It is tried again every 5 seconds.
- An event that does not match the contract is a defect of the program. It waits with its reason, and so do the later ones, until somebody acts.
- A connection exists only while something waits.
- The unit reports `events.published` (done, failed) by subject and `outbox.age` to K15.

## Security notes

- TLS 1.3 with X25519MLKEM768 only and certificates of the installation on both sides. A server with another name or a revoked certificate is refused, also when a connection was possible a moment ago.
- The server takes the workload from the certificate and lets it publish the subjects of its own contract, nothing else.
- Events carry identifiers and references, never content. Their data stays in the database of the unit until it is sent, and is deleted then.
