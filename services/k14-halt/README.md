# k14-halt

## Purpose

The kill switch of the installation: it takes orders to halt and to release, keeps the halts in force on several nodes and gives every component the current state. Design: [HLD](../../docs/components/K14-kill-switch/hld.md), [LLD](../../docs/components/K14-kill-switch/lld.md).

Every component can follow the state; people can halt, confirm, release and see halts; K14 halts the installation itself when K13 or K18 is missing; and it brings every change to the evidence chain, to the event transport and to K19. Its parts:

- the rules (`src/domain/halts`): what a halt is, who has to agree, when it ends, and what every change leaves for the evidence chain and for other components;
- the orders of people and of K21 (`src/domain/orders`): who may do what, with K03 and without it, and the signed release;
- the nodes (`src/adapters/replica`): all of them keep the same halts, and none vouches for halts that could be out of date;
- the ways to K03 and K18 (`src/adapters/permits`);
- what a change means for others (`src/domain/deliver`): one courier each for the entries of the evidence chain (`src/adapters/journal`), the events (`src/adapters/announcements`) and the revocations at K19 (`src/adapters/revocations`);
- what K15 gets to know about halts and about what waits for a second person (`src/adapters/levels`);
- the watchers (`src/domain/watch`): all that K14 does by itself (LLD 3.5), with what it hears from K13 and K15 and its questions to K13 and K18 (`src/adapters/signals`);
- the interface (`src/api`).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k14.halt.v1` | 0.8 | provided |
| `k14.events.v1` | 0.2 | provided: published on `mycelvion.k14.halts` |
| `k13.event-types.v1` | 0.47 | the fields of the entries `k14.halt`, `k14.release` and `k14.journal.gap` |
| `k03.decision.v1` | 0.6 | called: may this person halt, release or see it |
| `k18.key-service.v1` | – | called: signatures of releases (purpose `k14.release`), and whether K18 works |
| `k13.evidence.v1` | – | called: every change of a halt, whether K13 works, and through [go-trust](../../libs/go-trust/README.md) the reasons of refusals |
| `k19.action-token.v1` | – | called: `revoke` and `revokeBulk`, when `K19_ADDRESS` is set |
| `k02.identity.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |
| `k13.events.v1` | 0.3 | watched: `k13.heartbeat` and `k13.halted` |
| `k15.events.v1` | 0.3 | followed: `k15.anomaly` |
| `k15.telemetry.v1` | 0.19 | names of the measurements `halts.in-force`, `halts.age`, `confirmations.waiting` and `outbox.age` |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22. In the profile `development` one instance is enough, and instances without data form a cluster by themselves.

## Test

`go test ./...` in this directory. The tests with events start NATS in a container and need Docker.

- Rules: every command of a test goes to a node that has been running all the time and to one that was restored from a snapshot; both must have the same book afterwards.
- Nodes: up to three nodes run in one process with real certificates and files. The tests stop them, cut them off from the others, take their files away, and let their volumes hang or refuse every change. The network between them, and from other components to them, belongs to the tests (`replicatest`).
- Orders: a book in memory, with K03 and K18 played by the test, also when they do not answer.
- Watchers: against a clock that only the test moves, with a K13 and a K18 that go, come back, say that they are halted, or lose only their way to K14. The events also come over a real transport.
- Couriers: against the same clock, with receivers that are away, refuse a single thing, or come back. Every kind of entry goes to a K13 that checks it against its catalogue, every kind of event over a real transport, every scope against the contract of K19.
- Interface: the state goes to the client library that all components use, and two people halt and release the installation over real connections. The questions to K03 and the signatures of K18 are checked against their contracts.
- The unit runs against stand-ins of the trust kernel, and every operation of its contract is checked.
- Failures: three instances with other components that follow the halts. Each instance is once gone without a word and replaced by one with an empty volume, or cut off from the others; then the majority is lost, all start again, K13, K18, K03 and K02 are away, and K14 starts before all of them.
- `go test -v -run 'TestReach|TestInstance' ./src` writes down how long it takes until every component knows a halt and until K19 has revoked.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), and these, all with the prefix `MYCELVION_K14_`:

| Setting | Default | Meaning |
|---|---|---|
| `DATA_DIR` | – | Directory on the volume of this instance. No other instance may use it |
| `INSTANCES` | only in `development`: this one | `host:port` of all 3 or 5 instances, separated by commas, in the same order on every instance |
| `INSTANCE` | – | Number of this instance in that list, from 1. It stays the same as long as its volume |
| `RAFT_LISTEN` | `:8444` | Address on which this instance listens for the others |
| `RAFT_INSTANCES` | the hosts of `INSTANCES`, the port of `RAFT_LISTEN` | `host:port` at which the instances reach each other, if that is somewhere else |
| `FORM` | none | Permission to form a cluster: `first-start` or `after-loss` (LLD 3.8). `development` needs none |
| `FORM_UNTIL` | – | End of the permission, e.g. `2027-01-04T10:00:00Z`, at most 24 hours ahead and the same on every instance |
| `OBSERVATION_MINUTES` | `15` | How long a released halt is observed if the person does not say it, 1 to 1440 |
| `OBSERVATION_INSTALLATION_MINUTES` | `60` | The same for a halt of the installation |
| `K19_ADDRESS` | – | Address of K19, the same on every instance; without it there are no action tokens to revoke |
| `EVIDENCE_SILENCE` | `30s` | How long K13 may give no sign of life before everything stops, `15s` to `30s` |
| `KEYS_SILENCE` | `60s` | How long K18 may be missing before the installation only reads, `15s` to `60s` |

## Operations

- **Ports:** 8443 for the contract; 8444 only between the instances.
- **Ready** means that this instance vouches for the state. Otherwise the reason `majority` says what is missing, e.g. which instance cannot be reached.
- **Notices** in the health report need somebody although the unit works: `evidence chain` (K13 is missing, halted, or its heartbeats do not come), `keys` (K18 is missing or halted), `events` (the transport is missing or an event cannot be handled), and `journal`, `announcements` and `revocations`: something waits for K13, for the transport or for K19, with how much, since when and why. K14 tries again every five seconds. Only the instance that leads asks and delivers, so look at all of them.
- **Measurements** besides those of every unit: `halts.in-force` and `halts.age` by scope, and `confirmations.waiting` for halts and releases that a second person has to confirm, from every instance that vouches for the halts, so take the highest number; and from the instance that leads `outbox.age`, with the same names as the notices, for what a receiver does not take.
- **An entry that K13 refuses** holds up all later ones, because the chain has them in their order or not at all. K14 leaves none out. The notice `journal` has the reason; it is a defect of one of the two components, most likely different versions of the catalogue of entries.
- **First start:** give all instances `FORM=first-start` with the same `FORM_UNTIL` and start all of them. Afterwards the two settings do nothing; remove them. K14 waits for nobody: when K13 is not there 30 seconds later or K18 after 60, the installation begins with a system halt and an observation after it.
- **One instance lost:** start it again with the same number, with its volume or an empty one. It gets everything from the others. Wait until it is ready before another one is taken away.
- **Most volumes lost:** take away the volumes that are left, and start all instances with `FORM=after-loss` and a new `FORM_UNTIL`. Everything is halted then; LLD 3.8 says what has to be done before the release. Every loss needs a new permission.
- **Volume:** no backup, an old one would bring back old halts. It stays small: the halts and the changes of two hours. When it hangs or is full for five seconds, the instance counts as lost: the others go on, and its reason `majority` says that the volume of this node takes nothing. It comes back by itself when the volume does.

## Security notes

- Only people order through K01, never an agent, also not for a person; without a person only K21 does, and only for agents, tools and action types. K03 decides; while it is away, a role that it has confirmed in the last 30 days is enough to halt, never to release.
- A release takes effect only with the signatures of K18 about who agreed to what.
- The texts of people stay in the book. The evidence chain gets their hashes, components get neither texts nor people.
- The rules ask for no time, no chance and no other component, so that every node comes to the same result.
- The nodes accept only each other: certificate name `k14`, and for the messages of Raft the same cluster (LLD 3.8). A node without data neither forms a cluster without the operator nor votes.
- The files of a node are not encrypted by K14 (LLD 7); encrypt its volume.
