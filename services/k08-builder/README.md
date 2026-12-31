# k08-builder

## Purpose

Builds agents and tests them before they are published. Design: [HLD](../../docs/components/K08-agent-builder/hld.md), [LLD](../../docs/components/K08-agent-builder/lld.md).

Built so far: drafts of agents, each with a definition and a test set, what a complete test set still lacks, and test runs with their verdict. No model judges yet, so a rubric stays inconclusive and its run waits in the state `review`. Every other operation answers `k08.unavailable.not_built`. So does a draft that begins with a template.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k08.builder.v1` | 0.6 | provided: `listDrafts`, `createDraft`, `getDraft`, `updateDraft`, `deleteDraft`, `getSuite`, `putSuite`, `startTestRun`, `listTestRuns`, `getTestRun`, `stopTestRun`, `getCaseResult`, `callSimulatedTool` |
| `k08.test-case.v1` | 0.2 | checked when a test set is saved |
| `k08.events.v1` | 0.3 | published: `k08.test-run.completed` |
| `k06.runtime.v1` | 0.6 | called: `startTest`, `getTest`, `stopTest` for every test of an agent |
| `k04.registry.v1` | 0.8 | called: `registerEntry` for a new agent, `getEntry` and `listEntries` for who may read, `getVersion`, `checkAdmission` for who writes into a knowledge space |
| `k04.manifest.v1` | 0.2 | says what a definition still lacks |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K04, K13 and a PostgreSQL database of its own. Agents are tested as soon as K06 answers.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and the event transport in containers. K02, K03 and K13 are the stand-ins of [go-trust](../../libs/go-trust/README.md); K03 plays the rules that every installation starts with. K04 is a stand-in of the tests. So is K06 ([`tests/standin`](tests/standin/runtime.go)): it takes tests as its contract says, asks the simulator, and has a script in place of the agent.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K08_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K08_K04_ADDRESS` | – | Where K04 answers |
| `MYCELVION_K08_K06_ADDRESS` | – | Where K06 answers |
| `MYCELVION_K08_TESTS_AT_ONCE` | 4 | How many tests run at K06 at the same time, for all instances together (1 to 100). All instances need the same number |

Four changes run at a time in each instance; others wait. `MYCELVION_K08_DATABASE_CONNECTIONS` has to be larger than four, so that readers find a free connection.

## Operations

Health as in every unit. One log line per request, without content.

| What does not answer | What the unit does |
|---|---|
| K02, K04 | `halted.provider`: nobody knows who may see a draft. Without K02 the simulator answers no tool either |
| K03 | Changes answer `halted.provider`. Reading goes on as long as K04 answers, which asks K03 itself |
| K06 | A new test run answers the error of K06, and there is no run. One that has begun ends as `aborted` with the code of the error. When K06 only has no free place, the tests wait |
| K13 | Drafts go on as long as K03 and K04 can prove what they decide and register. A test run ends as `aborted` with `k08.halted.evidence`, because nobody could prove its verdict. A refusal that K08 itself has to prove, such as that of a caller which the contract does not name, answers `halted.evidence` |
| Event transport | Events wait in the database; the health report has the notice `events of test runs` |
| Database | Everything answers `halted.provider`, and the unit is not ready |

The notices `tests of agents` and `verdicts of test runs` in the health report say that runs do not go on, and why. When an instance ends in the middle of a step, another one takes that test within a minute.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person behind it. Agents read and change nothing here.
- K08 has no rights of its own. Who may read a draft is who may read its entry in K04, asked with the token of the person; who may change it is who may manage the entry, which K03 decides about the entry as K04 knows it at that moment. Everybody else gets "not found".
- A definition can be wrong or incomplete in a draft. K04 checks it again before it becomes a version.
- Conditions in test cases are compiled when a test set is saved, see no more than one value, and have a limit for their cost.
- Agents in tests reach nothing but the data of the case: K06 runs them without a delegation, K08 answers their tools, and K10 is the only component that they really call.
- K06 is the only caller of the simulator. It asks with its certificate, and only about tests that run.
- K08 asks K06 on its own account and for no other purpose than `system.agent-test`.
- Test sets have invented data only (contract `k08.test-case.v1`), and so have transcripts. The database has one pseudonym for each test run, that of the person who has started it. Who answers for an agent is in K04.
