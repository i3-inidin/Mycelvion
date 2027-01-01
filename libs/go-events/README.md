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

**A follower must survive an old event that comes again, also after newer ones.** Neither `Follow` nor `Watch` prevents that: `Follow` recognises a repeat only among the last 1,000 events since the unit's start, `Watch` recognises none, and a consumer that is made anew begins with the oldest event of the stream. Whoever takes a state from an event therefore does one of these:

- It keeps the time (`time` of the event) or the version that the owner gives, and ignores an event that is older than what it has. A record that is deleted takes this memory with it, so the time or version stays as long as the stream keeps events.
- It takes the event only as a hint, and reads the state at the owner. Before something that cannot be undone, such as a deletion, it always does this.

Every such follower has a test for it: the newer event first, then the older one, and the state stays that of the newer.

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

`transport.Configuration` returns the configuration of the NATS server for the units of an installation, `transport.Compare` says how one that is there differs from it, and `transport.Prepare` makes the streams and consumers that are missing. In an installation [k18-installer](../../services/k18-installer/README.md) runs them, at the beginning and with every update. `Prepare` says for each stream and consumer whether it has made it, found it right or found it different. It changes and deletes nothing that is there: a shorter retention or a smaller stream would delete events. What is different names each setting. A stream or a consumer that no unit needs is `different`, too, for example one of an older release. `transport.CheckRights` asks the server whether it works with the rights of these units.

## Operations

- A unit starts and works without the transport. The notice `events` in its health report says that the connection is missing, that an event cannot be handled and why, or that an event was refused.
- An event that does not match its contract is refused: it is logged with its identifier, stays in the stream of its provider until the retention ends, and the notice stays until the unit starts again. It is never handled in part.
- Streams keep events for seven days by default, one stream per component.
- The unit reports `events.published`, `events.handled` (done, failed, refused, repeated) and `events.delay` to K15, by subject.

- **Has the server read its new rights?** It takes them only after the signal `HUP`, and nobody can read them from it. So the configuration gives the administrator one more right: to publish to a subject with the SHA-256 of everything in it except where the server finds its files. `transport.CheckRights` sends an empty message there. A server that still has the configuration of another release refuses it. One that does not answer within five seconds leaves the item `unknown`, with the error. Nobody can listen to this subject, and no stream keeps it. It does not show what somebody has changed by hand in the file; `transport.Compare` does.

## Security notes

- TLS 1.3 with X25519MLKEM768 only and certificates of the installation on both sides. The server takes the workload from the certificate.
- A workload can publish the subjects of its own contract and read its own places in the subjects it follows, nothing else. It cannot create streams or consumers: JetStream does not check the rights of whoever creates one, so a unit that could would reach every event.
- The server takes an empty list of subjects for no limit. The configuration therefore refuses every subject to a unit that publishes nothing. `allow_responses` would lift this for the subjects at which others wait for an answer, so whoever adds it gives such a unit a way to publish.
- The server checks a certificate only when a connection starts and does not know the revocation list of K22. A revoked workload must also be taken out of the server's configuration.
- Whoever asks the server names the subject for its answer, and the server sends the answer with its own rights. A unit that publishes or follows can therefore have answers stored in the stream of another component: receipts, refusals, and events that it follows. It cannot make an event of its own that way, and followers refuse what is no event of the contract and say so in their health report. But it can let an old event that it follows come again, after newer ones. A follower recognises that only among the last 1,000 events since its start, so every follower compares or asks the owner (see above). Such answers also take space, and in a full stream the oldest events go first. The server refuses `$JS.>` as a subject for answers, so no answer becomes an order to the server.
- Events carry identifiers and references, never content.
