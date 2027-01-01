# go-events

## Purpose

Events between components over NATS JetStream ([ADR-0036](../../docs/decisions/ADR-0036.md)). Consumers: every Go service that publishes or follows events, first `k13-acceptor`, `k13-checkpoint`, `k14-halt`, `k02-directory` and `k03-decision`.

| Package | What it does |
|---|---|
| `events` | Publishes the events of a unit's contract, and follows or watches those of others |
| `transport` | Who may publish and follow what, the streams and consumers, and the configuration of the NATS server, all from the contracts |
| `eventstest` | A real NATS server in a container for tests |

- `Bus.Publish` returns when the event is stored. An event that belongs to a change goes through the outbox of [go-store](../go-store/README.md) and is published from there.
- `Bus.Follow` handles every event of a subject: in order, one at a time, at least once, also those from the time in which the unit did not run. After an error the same event comes again and later ones wait.
- `Bus.Watch` handles only the events of the moment. It is for signs of life.

Nothing relies on events for proof or for a halt: evidence is written with K13's contract, and the halt state is read with K14's.

## Contracts

The library checks every event against the contract of its provider, before it is published and when it arrives. Types, subjects and consumers come from the `kNN.events.v1` contracts.

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-events`. The tests start the NATS image pinned in `eventstest` with Docker.

## Configuration

Settings of a unit with events, in addition to those of [go-service](../go-service/README.md):

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_EVENTS_ADDRESS` | – | `host:port` of the server |
| `MYCELVION_<KNN>_EVENTS_SERVER` | `k18-nats` | Name in the certificate of the server |

`transport.Configuration` returns the configuration of the NATS server for the units of an installation, `transport.Prepare` makes the streams and consumers that are missing. Both run with the installation and with every update, as the workload that administers the transport. `Prepare` says for each stream and consumer whether it has made it, found it right or found it different. It changes and deletes nothing that is there: a shorter retention or a smaller stream would delete events. What is different names each setting. A stream or a consumer that no unit needs is `different`, too, for example one of an older release.

## Operations

- A unit starts and works without the transport. The notice `events` in its health report says that the connection is missing, that an event cannot be handled and why, or that an event was refused.
- An event that does not match its contract is refused: it is logged with its identifier, stays in the stream of its provider until the retention ends, and the notice stays until the unit starts again. It is never handled in part.
- Streams keep events for seven days by default, one stream per component.
- The unit reports `events.published`, `events.handled` (done, failed, refused, repeated) and `events.delay` to K15, by subject.

## Security notes

- TLS 1.3 with X25519MLKEM768 only and certificates of the installation on both sides. The server takes the workload from the certificate.
- A workload can publish the subjects of its own contract and read its own places in the subjects it follows, nothing else. It cannot create streams or consumers: JetStream does not check the rights of whoever creates one, so a unit that could would reach every event.
- The server takes an empty list of subjects for no limit. The configuration therefore refuses every subject to a unit that publishes nothing.
- The server checks a certificate only when a connection starts and does not know the revocation list of K22. A revoked workload must also be taken out of the server's configuration.
- Events carry identifiers and references, never content.
