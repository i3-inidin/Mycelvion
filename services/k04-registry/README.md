# k04-registry

## Purpose

Keeps what may run on the platform: agents, models, tools, skills, knowledge spaces, apps and workflows, with their versions and with their admissions per area. Design: [HLD](../../docs/components/K04-registry-marketplace/hld.md), [LLD](../../docs/components/K04-registry-marketplace/lld.md).

Built so far: the entries, with who answers for them, their versions, admissions by two people, what happens to an admission after that, the block of an agent because of an incident until K08 has tested it again, and the check with which components ask whether something may run. Not built are the directory of agents, the list of external agents, `getSkill`, and the admission of people-related agents; all of them answer `k04.unavailable.not_built`. The [LLD](../../docs/components/K04-registry-marketplace/lld.md) says in section 9 what each of them waits for.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k04.registry.v1` | 0.11 | provided: `listEntries`, `registerEntry`, `getEntry`, `changeEntry`, `listVersions`, `registerVersion`, `getVersion`, `listAdmissions`, `requestAdmission`, `getAdmission`, `decideAdmission`, `changeAdmissionState`, `checkAdmission` |
| `k04.manifest.v1` | 0.4 | checked when a version is registered |
| `k04.events.v1` | 0.3 | published: `k04.entry.changed`, `k04.admission.changed` |
| `k08.builder.v1` | 0.11 | called: `getTestRun`, for agents of the platform |
| `k08.events.v1` | 0.3 | followed: results of revalidations |
| `k21.report.v1` | 0.2 | followed: consequences of incidents, for `revalidate` |
| `k02.identity.v1`, `k03.decision.v1`, `k03.catalogues.v1`, `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, a PostgreSQL database of its own and the event transport. Without K08 it starts, but no agent of the platform can be proposed.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. K02, K03 and K13 are the stand-ins of [go-trust](../../libs/go-trust/README.md); K03 plays the rules that every installation starts with. K08 is a stand-in of the tests.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K04_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K04_K08_ADDRESS` | – | Where K08 says how the tests of an agent ended |
| `MYCELVION_K04_KINDS` | `agent,model` | The kinds that can be registered, separated by commas: `agent`, `tool`, `skill`, `knowledge_space`, `model`, `app`, `workflow`. What is registered already stays when its kind is taken away |

Four changes run at a time in each instance; others wait. `MYCELVION_K04_DATABASE_CONNECTIONS` has to be larger than four, so that readers find a free connection.

## Operations

Health as in every unit. One log line per request, without content.

The health report has two notices. The unit does its work all the same:

- `events of changes`: the event transport does not take events, since when and why. The changes are effective and proven; their events are sent later in their order.
- `admissions whose time is over`: such admissions cannot be written down, proven and announced, and why. The check says all the same that they have expired.

What components learn from the check comes from the database, so every instance knows a change as soon as it has taken effect.

| What does not answer | What the unit does |
|---|---|
| K02 | `halted.provider`. After a minute without its list of revocations also for components, and the unit is not ready |
| K03 | Changes, and what people read, answer `halted.provider`. The unit is not ready until it has read the catalogues of K03 once; it keeps those it has read |
| Event transport | Changes are effective and proven, and their events are sent later. An incident blocks an agent only when its event comes; K21 makes an incident of it when an admitted agent of the platform stays without its block (K21 LLD 2.2) |
| K08 | Nobody can propose an agent of the platform, and no patch version of one takes over its admission: `unavailable.provider`, or what K08 says, e.g. `halted.provider`. Everything else goes on |
| K13 | Nothing is changed: `halted.evidence`. Reading and the check go on. Events of incidents wait, and the notice `events` says so |
| Database | Everything answers `halted.provider`, and the unit is not ready |

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person behind it where the contract says so. Agents read and change nothing here.
- K03 decides about every change and about everything a person reads. An entry that somebody may not read is answered like one that does not exist.
- Nobody admits what they had a part in: K03 refuses the owner of the entry, K04 also the author of the version and whoever asked (`k04.forbidden.self_admission`, in the evidence chain).
- An agent of the platform is proposed only when K08 has a passed run of exactly its manifest. K04 asks with the token of whoever proposes it.
- An agent that an incident blocks comes back only with a run that K08 has passed since then, confirmed by the responsible person of its entry. Neither a suspension nor another admission of the same version gets around that.
- A change takes effect only when it is in the evidence chain. If the database fails after that, the chain names a change that did not take place; the caller got an error.
- The database has pseudonyms, no names of people.
- A manifest of an agent or a tool that ranks, scores or assesses people is refused (`k04.invalid.purpose`), and the refusal is in the evidence chain. No setting allows it.
