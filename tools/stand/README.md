# Stand

Runs the whole platform from the images of its units on one machine and checks how the units work together (ADR-0043). It is made for CI and needs only Docker. It decides nothing about the runtime of a real installation.

The stand knows no unit. It reads `services/*/unit.json` (contract `k18.unit.v1`) and makes from the descriptions and the contracts what connects the units: addresses, rights on the event transport, databases, networks and the calls of the checks. A unit that has a configuration gets the document `tests/configuration.json` of its service. A new service with a `unit.json` is therefore part of the next run without a change here.

## Commands

| Command | What it does |
|---|---|
| `stand edges` | Shows who calls and follows whom. It fails when a description names a connection that the contracts do not allow |
| `stand -tag <tag> start` | Lets every program that is not ours check its files, starts K22's development stand-in, gives the database and the event transport their certificates, creates databases and streams, and starts all units |
| `stand check closed` | Calls every operation of every unit as every component that may call it and as one that may not, and every program as a component that does not use it, while the trust kernel is missing. Every answer must be a halt. The way that a program has to others must be shut to everyone else. Then it asks the stores of K15 whether they have something from every unit, and nothing of what a broken unit might send, whether all rules of the alerts work and the right ones fire, and whether the dashboards get an answer to every question of every panel |
| `stand report` | Shows the state, the memory and the last messages of all containers |
| `stand stop` | Ends everything and deletes what was stored |

The images come from `tools/containers/build.sh`. The stand keeps its files, including the keys of the test installation, in the directory of the flag `-directory`; `stop` deletes it.

## Containers

- Two networks: `platform` has no way to the outside; only a unit whose description names something outside is also in `outside`.
- Every unit gets only its own directories, a read-only root file system and no rights. A unit whose instances know each other runs as often as its description says; its name leads to any of them.
- A program that is not ours is in a network that it shares only with its companion, runs as the user and with the rights its description names, keeps its data in a volume, and finds the files of its service in a directory that it cannot change. If it calls others, it finds its companion there at `companion:8480`. The companion lets in the units that name the program, and those of other components that the program names.
- PostgreSQL and NATS accept only TLS 1.3 with post-quantum algorithms and certificates of the installation. Their certificates are files that the stand writes once at the start.
