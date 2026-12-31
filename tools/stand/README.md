# Stand

Runs the whole platform from the images of its units on one machine and checks how the units work together (ADR-0043). It is made for CI and needs only Docker. It decides nothing about the runtime of a real installation.

The stand knows no unit. It reads `services/*/unit.json`, and `unit.<part>.json` for further units of the same program (contract `k18.unit.v1`), and makes from the descriptions and the contracts what connects the units: addresses, rights on the event transport, databases, networks and the calls of the checks. A unit that has a configuration gets the document `tests/configuration.json` of its service. A new service with a `unit.json` is therefore part of the next run without a change here.

## Commands

| Command | What it does |
|---|---|
| `stand edges` | Shows who calls and follows whom. It fails when a description names a connection that the contracts do not allow |
| `stand -tag <tag> start` | Lets every program that is not ours check its files, starts K22's development stand-in, gives the database and the event transport their certificates, creates databases and streams, lets programs that are not ours make their tables, and starts all units and the outside world |
| `stand check closed` | Ends the units of the trust kernel for a while. Then it calls every operation of every other unit as every component that may call it and as one that may not, and every program as a component that does not use it. Every answer must be a halt; only what the design lets go on answers, such as the state of the features (K18 LLD part 2, 4.4) and the revocation of action tokens (K19 LLD 5.2). What is meant for callers from outside, it calls at the outer door of the unit as somebody who shows nothing, and they must not get in. The ways that a program has to others and to its database must be shut to everyone else. Then it asks the stores of K15 whether they have something from every unit, nothing of what a broken unit might send, whether all rules of the alerts work and the right ones fire, and whether the dashboards get an answer to every question of every panel. At the end it starts the trust kernel again |
| `stand check path` | Waits until every unit says that it is ready. Then two people sign in at the identity provider and ask K10 for a new provider of models: one who may do so and gets it, and one who may not and is refused. Every step of both must be in the evidence chain under one run: the sign-in, every token, the decision and the change. An auditor of the area finds them, somebody else does not, and a signed checkpoint with a time stamp from outside covers them. Nothing may need a second attempt |
| `stand check wiring` | Waits until nothing is halted any more: after K13 was away, K14 watches for a while before everything goes on. Then it calls every operation of every unit as every component that may call it, with the certificate of that component and, where the contract asks for a person, with a token that K02 has exchanged for it. The person has no special rights, so a denial is a good answer. A halt, an error in the unit, a provider that is missing, or a caller that is not known shows a connection that does not work. A component that may not call the operation must be refused at the edge, and every refusal must name its entry in the evidence chain. At the end it lists the operations that are not built yet |
| `stand check keys` | Lets every component use its keys at K18, with the client of all Go units ([go-trust](../../libs/go-trust/README.md)). It tries every purpose of the key rules: the component signs, and the published keys must prove it, or it encrypts something and reads it again. Another component must be refused. Then K13 makes a ring for an external party and has it destroyed: K17 has to answer about legal holds, nobody may open anything with the ring any more, and K18 must sign a certificate that the evidence chain has. The keys of a person may open only while this person is behind the call. At the end the evidence chain must have the part of K18's journal in which the check began. It also lists the purposes that have no key, because no component has asked for one |
| `stand check outages` | Takes the power from one part of the platform after the other, or lets it hang, while people and components go on with their work four times over: somebody asks K10 for its models, K01 gets a new token for them, somebody else signs in, and K17 gets a data key. What needs the part must stop in time and with a halt, and everything else must go on without a single failure. Every call that got something must be in the evidence chain. When the part is back, everything must work again without help. The first outage takes all units that nobody needs for this, the last one takes everything at once. The measured times are in the output, and in the summary of a run in CI. The table of outages is in `src/checks/outages.go`; it takes about a quarter of an hour, so only an acceptance run has it (`.github/workflows/acceptance.yml`) |
| `stand report` | Shows the state, the memory and the last messages of all containers |
| `stand stop` | Ends everything and deletes what was stored |

The images come from `tools/containers/build.sh`. The stand keeps its files, including the keys of the test installation, in the directory of the flag `-directory`; `stop` deletes it.

## The outside world

An installation needs a customer with an identity provider, and hosts at which people reach it. The stand plays the customer (`src/outside`) and gives every unit with an outer door its host. The certificates come from an authority that exists only while the stand runs:

| Host | What answers |
|---|---|
| `idm.example.org` | Keycloak with the realm `customer`, behind a program of the stand, because Keycloak has no certificate that K02 accepts and cannot check that of the platform |
| `mycelvion.example.org` | The unit whose description has the door `people`, which is K01. It also lets browsers through to K02 for signing in, and the identity provider for the keys of K02 |
| `tsa.example.org` | The time-stamping authority of the operator (RFC 3161), for the checkpoints of K13 |

The customer has a group for every group that the shipped rules of K03 name, with two people in each, for example `auditors-1` and `auditors-2`, and two people without any of these rights, `staff-1` and `staff-2`. Their passwords are new in every run. In the configuration document of a unit, a certificate with the text `of the outside world of the stand` stands for that of the authority.

## Containers

- Two networks: `platform` has no way to the outside; only a unit whose description names something outside, or has a door, is also in `outside`. One with a door finds its certificate in `/run/door` and answers at port 443.
- Every unit gets only its own directories, a read-only root file system and no rights. A unit whose instances know each other runs as often as its description says; its name leads to any of them.
- Settings follow from the descriptions. The only others make a run shorter: K14 observes for one minute after a halt, not for 15.
- A program that is not ours is in a network that it shares only with its companion, runs as the user and with the rights its description names, keeps its data in a volume, has its temporary directories for itself alone, and finds the files of its service in a directory that it cannot change. If it calls others, it finds its companion there at `companion:8480`, and its database, if it has one, at `companion:5432`. The companion lets in the units that name the program, and those of other components that the program names.
- PostgreSQL and NATS accept only TLS 1.3 with post-quantum algorithms and certificates of the installation. Their certificates are files that the stand writes once at the start.
