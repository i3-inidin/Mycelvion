# k14-halt

## Purpose

The kill switch of the installation: it takes orders to halt and to release, keeps the halts in force on several nodes and gives every component the current state. Design: [HLD](../../docs/components/K14-kill-switch/hld.md), [LLD](../../docs/components/K14-kill-switch/lld.md).

The unit is being built. Every component can follow the state, and people can halt, confirm, release and see halts. K14 does not halt by itself yet, and what happens is not sent on to K13, K19 and the event transport yet: it waits in the replicated state. Its parts:

- the rules (`src/domain/halts`): what a halt is, who has to agree, when it ends, and what every change leaves for the evidence chain and for other components;
- the orders of people and of K21 (`src/domain/orders`): who may do what, with K03 and without it, and the signed release;
- the nodes (`src/adapters/replica`): all of them keep the same halts, and none vouches for halts that could be out of date;
- the ways to K03 and K18 (`src/adapters/permits`);
- the interface (`src/api`).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k14.halt.v1` | 0.5 | provided |
| `k14.events.v1` | 0.2 | the form of the events |
| `k13.event-types.v1` | 0.35 | the fields of the entries `k14.halt` and `k14.release` |
| `k03.decision.v1` | 0.4 | called: may this person halt, release or see it |
| `k18.key-service.v1` | – | called: signatures of releases (purpose `k14.release`) |
| `k02.identity.v1`, `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22. In the profile `development` one instance is enough, and instances without data form a cluster by themselves.

## Test

`go test ./...` in this directory; no containers.

- Rules: every command of a test goes to a node that has been running all the time and to one that was restored from a snapshot; both must have the same book afterwards.
- Nodes: up to three nodes run in one process with real certificates and files. The tests stop them, cut them off from the others (`replicatest`) and take their files away.
- Orders: a book in memory, with K03 and K18 played by the test, also when they do not answer.
- Interface: the state goes to the client library that all components use, and two people halt and release the installation over real connections. The questions to K03 and the signatures of K18 are checked against their contracts.
- The unit runs against stand-ins of the trust kernel, and every operation of its contract is checked.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)) and of the trust kernel ([go-trust](../../libs/go-trust/README.md)), and these, all with the prefix `MYCELVION_K14_`:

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

## Operations

- **Ports:** 8443 for the contract; 8444 only between the instances.
- **Ready** means that this instance vouches for the state. Otherwise the reason `majority` says what is missing, e.g. which instance cannot be reached.
- **First start:** give all instances `FORM=first-start` with the same `FORM_UNTIL` and start all of them. Afterwards the two settings do nothing; remove them.
- **One instance lost:** start it again with the same number, with its volume or an empty one. It gets everything from the others. Wait until it is ready before another one is taken away.
- **Most volumes lost:** take away the volumes that are left, and start all instances with `FORM=after-loss` and a new `FORM_UNTIL`. Everything is halted then; LLD 3.8 says what has to be done before the release. Every loss needs a new permission.
- **Volume:** no backup, an old one would bring back old halts. It stays small: the halts and the changes of two hours.

## Security notes

- Only people order through K01, never an agent, also not for a person; without a person only K21 does, and only for agents, tools and action types. K03 decides; while it is away, a role that it has confirmed in the last 30 days is enough to halt, never to release.
- A release takes effect only with the signatures of K18 about who agreed to what.
- The texts of people stay in the book. The evidence chain gets their hashes, components get neither texts nor people.
- The rules ask for no time, no chance and no other component, so that every node comes to the same result.
- The nodes accept only each other: certificate name `k14`, and for the messages of Raft the same cluster (LLD 3.8). A node without data neither forms a cluster without the operator nor votes.
- The files of a node are not encrypted by K14 (LLD 7); encrypt its volume.
