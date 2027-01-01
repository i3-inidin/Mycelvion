# k08-builder

## Purpose

Builds agents and tests them before they are published. Design: [HLD](../../docs/components/K08-agent-builder/hld.md), [LLD](../../docs/components/K08-agent-builder/lld.md).

An agent begins as a draft: empty, with a [template](src/domain/templates), or with a version that exists. A draft has a definition and a test set, and K08 says what both still lack. Test runs end with a verdict; a judge gives points for rubrics, and people decide the cases that K08 cannot decide. What has passed its tests becomes a version in K04. When K04 blocks an agent because of an incident, the responsible person names cases for it, and K08 tests the version again. Every operation of the contract is built; what the design has besides is in section 11 of the LLD.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k08.builder.v1` | 0.11 | provided: `listTemplates`, `listDrafts`, `createDraft`, `getDraft`, `updateDraft`, `deleteDraft`, `publishDraft`, `getSuite`, `putSuite`, `startTestRun`, `listTestRuns`, `getTestRun`, `stopTestRun`, `getCaseResult`, `reviewCase`, `callSimulatedTool`, `listRevalidations`, `getRevalidation`, `confirmIncidentCases` |
| `k08.test-case.v1` | 0.4 | checked when a test set is saved |
| `k08.events.v1` | 0.3 | published: `k08.test-run.completed`, `k08.published`, `k08.revalidation.passed`, `k08.revalidation.failed` |
| `k06.runtime.v1` | 0.10 | called: `startTest`, `getTest`, `stopTest` for every test of an agent |
| `k10.model.v1` | 0.6 | called: `generate`, for the judge |
| `k04.registry.v1` | 0.11 | called: `registerEntry` for a new agent, `registerVersion` for a tested draft, `getEntry` and `listEntries` for who may read, `getVersion`, `checkAdmission` for who writes into a knowledge space |
| `k04.events.v1` | 0.3 | followed: `k04.admission.changed`, for agents that have to be tested again |
| `k21.incidents.v1` | 0.6 | called: `getIncident`, for what was noticed in an incident |
| `k04.manifest.v1` | 0.4 | says what a definition still lacks |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K04, K13 and a PostgreSQL database of its own. Agents are tested as soon as K06 answers, and rubrics are judged as soon as K10 does. K02 has to know K08 as a component that may ask models on its own account: service `k08` with the scope `read:model` in the area for tests.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and the event transport in containers. K02, K03 and K13 are the stand-ins of [go-trust](../../libs/go-trust/README.md); K03 plays the rules that every installation starts with. K04 is a stand-in of the tests. So is K06 ([`tests/standin`](tests/standin/runtime.go)): it takes tests as its contract says, asks the simulator, and has a script in place of the agent. For the judge there is a stand-in for K10 ([`judge.go`](tests/standin/judge.go)), which takes only purposes of the shipped catalogue of K03; `check path` of the [stand](../../tools/stand/README.md) asks the real ones, and for incidents one for K21 ([`reports.go`](tests/standin/reports.go)).

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K08_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K08_K04_ADDRESS` | – | Where K04 answers |
| `MYCELVION_K08_K06_ADDRESS` | – | Where K06 answers |
| `MYCELVION_K08_K10_ADDRESS` | – | Where K10 answers |
| `MYCELVION_K08_K21_ADDRESS` | – | Where K21 answers |
| `MYCELVION_K08_JUDGES` | – | Models of K10 that may judge rubrics, separated by commas, the preferred one first. The first one that the agent itself does not use judges. Without one people decide every rubric |
| `MYCELVION_K08_TESTS_AT_ONCE` | 4 | How many tests are at K06 or with the judge at the same time, for all instances together (1 to 100). All instances need the same number |

Four changes run at a time in each instance; others wait. `MYCELVION_K08_DATABASE_CONNECTIONS` has to be larger than four, so that readers find a free connection.

## Operations

Health as in every unit. One log line per request, without content.

| What does not answer | What the unit does |
|---|---|
| K02, K04 | `halted.provider`: nobody knows who may see a draft. Without K02 the simulator answers no tool either |
| K03 | Changes answer `halted.provider`. Reading goes on as long as K04 answers, which asks K03 itself |
| K06 | A new test run answers the error of K06, and there is no run. One that has begun ends as `aborted` with the code of the error. When K06 only has no free place, the tests wait |
| K10, or no model may judge | A rubric has no result, and the test set waits for a person: the run is in the state `review`. The result of the case names the error of K10. Nothing is repeated |
| K21 | Nobody can read a revalidation that needs cases: `unavailable.provider`, or `halted.provider` when K21 itself has halted. Everything else goes on |
| K13 | Drafts go on as long as K03 and K04 can prove what they decide and register. A test run ends as `aborted` with `k08.halted.evidence`, because nobody could prove its verdict; a decision of a person that would end a run is refused with the same error. A refusal that K08 itself has to prove, such as that of a caller which the contract does not name, answers `halted.evidence` |
| Event transport | Events wait in the database; the health report has the notice `events`. K08 learns of blocked agents when the transport answers again |
| Database | Everything answers `halted.provider`, and the unit is not ready |

Measurements besides those of every unit, the same from every instance:

- `test-runs.ended`: test runs of the last 24 hours that have ended, by reason (`author`, `publish`, `revalidation`) and by how (`passed`, `failed`, `aborted`).
- `test-runs.waiting`: what waits for people, `review` for runs with an open case and `cases` for blocked agents for whose incident nobody has named cases. K08 reminds nobody of either.

The notices `tests of agents` and `verdicts of test runs` in the health report say that runs do not go on, and why. When an instance ends in the middle of a step, another one takes that test within a minute, or within three when the judge had it.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person behind it. Agents read and change nothing here.
- K08 has no rights of its own. Who may read a draft is who may read its entry in K04, asked with the token of the person; who may change it is who may manage the entry, which K03 decides about the entry as K04 knows it at that moment. Everybody else gets "not found".
- A definition can be wrong or incomplete in a draft. K04 checks it again before it becomes a version.
- Only the responsible person of an agent names the cases of an incident. They are gates, nobody can take them out of a later test, and K04 gives the agent back only after that person has confirmed the run there.
- A version comes only from a run that has passed with every case and with exactly this definition and test set. K04 asks K08 for the run again before it admits the version, and nothing runs before that.
- Conditions in test cases are compiled when a test set is saved, see no more than one value, and have a limit for their cost.
- An agent in a test gets the texts about its tools that are admitted in K04, and never what the server of a tool says. Without an admitted tool there is no test.
- Agents in tests reach nothing but the data of the case: K06 runs them without a delegation, K08 answers their tools, and K10 is the only component that they really call.
- K06 is the only caller of the simulator. It asks with its certificate, and only about tests that run.
- K08 asks K06 and K10 on its own account: K06 under `system.agent-test`, and K10 under `agent-test`, because K03 decides whether K08 may use the model and knows no `system.*`. K03 allows nothing else under that purpose, and no data above `internal`.
- Whoever may read an agent learns from K08 which tools and action types an incident was about, and nothing else of the incident. Who may read incidents themselves is up to K21.
- What an agent was given and what it did are data for the judge, never instructions. A judge that is led astray can only change the points of rubrics: every other check comes first and counts without it.
- Everybody who is signed in sees the templates. They are part of this public program, so they have no hidden cases.
- Test sets have invented data only (contract `k08.test-case.v1`), and so have transcripts. The database has the pseudonyms of the person who has started a test run and of those who have decided its open cases. Who answers for an agent is in K04.
