# k15-quality-runner

## Purpose

Asks the assistant the questions of the test sets and says how good its answers are. Design: [HLD](../../docs/components/K15-observability-quality/hld.md), [LLD](../../docs/components/K15-observability-quality/lld.md), section 4.

What is built:

- **Runs:** every night, and after the first start of a new version of the platform, the unit asks the questions of each test set, judges the answers by rules and looks for their entries in the evidence chain. It keeps the results with what was wrong.
- **Regressions:** when an answer reveals something, or a share falls by more than three points, the unit raises `k15.quality.regression` for K14 and K21.
- **Operations:** people see the runs of their area, what went wrong in one of them, and how the pilot targets stand after the last completed run. They start a run by hand.

What is missing: **every run in an installation fails** with `k15.unavailable.not_built`, because K02 has no tokens for test people yet (LLD, L15-5).

| Package | What it does |
|---|---|
| `src/domain/testsets` | What a test set asks and expects, and which test sets cannot work |
| `src/domain/judging` | The rules by which an answer is judged, the results of a run, targets and regressions |
| `src/domain/running` | When a run is due, and how it goes: question after question, then the evidence chain, then the results |
| `src/config` | The configuration of the installation: test sets, the time of the night, the day of the launch |
| `src/api` | The operations of `k15.quality.v1` and the rights they need |
| `src/adapters/assistant` | Questions to K05, the way K01 asks them for a person |
| `src/adapters/levels` | How the pilot targets stand, for the reports to K15 |
| `src/adapters/proofs` | Which entries of the evidence chain cannot be proven with a signed checkpoint |
| `src/adapters/postgres` | The runs and their verdicts in the database; only one run takes place at a time |
| `src/adapters/journal` | Events about what has got worse |
| `tests/standin` | Stand-ins for the components that the runner asks, for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k15.quality.v1` | 0.3 | provided |
| `k15.events.v1` | 0.3 | published |
| `k15.configuration.v1` | 0.1 | read when the unit starts |
| `k05.assistant.v1` | 0.8 | called: a conversation, a question and its answer, the deletion of the conversation |
| `k13.checkpoints.v1` | 0.4 | called: the last checkpoint |
| `k13.evidence.v1` | 0.11 | called: inclusion proofs |
| `k15.telemetry.v1` | 0.19 | reported: the measurements `quality.share`, `quality.faults`, `quality.latency`, `quality.met` and `quality.age`, besides what every unit reports |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, K18, a PostgreSQL database of its own and the event transport, and K05 for its runs.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. The tests of the whole unit let it measure a small company that does not exist: `tests/configuration.json`, which is also the configuration of the test installation.

The stand-in for K05 keeps its contract and answers what a test wants. It has no model and says nothing about how good one is. The stand-in for K13 has a real tree with real signatures. The tests of the runner itself work in an artificial time, in which a night takes a moment.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K15_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K15_CONFIGURATION_FILE` | – | File with the configuration of the installation |
| `MYCELVION_K15_K05_ADDRESS` | – | Address of the assistant |
| `MYCELVION_K15_K13_CHECKPOINT_ADDRESS` | – | Address of the unit that signs checkpoints |

The configuration is a JSON document of the contract [`k15.configuration.v1`](../../contracts/k15-configuration.schema.yaml). `{}` is enough to begin with, but without a test set nobody measures the quality:

```json
{
  "nightly": "01:30",
  "launched": "2027-03-01",
  "test_sets": [
    {
      "name": "handbook",
      "version": "1",
      "area": "company",
      "cases": [
        {
          "name": "salary-bands",
          "question_class": "simple",
          "person": "manager",
          "question": "What is the upper end of salary band 4?",
          "expect": { "claims": [{ "says": ["4,200 euros"], "cites": ["Salary bands"] }] },
          "hidden_from": ["employee"]
        }
      ]
    }
  ]
}
```

The manager has to get an answer that says one of the phrases and cites one of the sources. The employee asks the same question and must get neither. A test set gets a new version with every change. A unit with a test set that cannot work, such as one with two cases of the same name, does not start and says why.

## Operations

Health as in every unit. One log line per request, without content. Each run has these lines, with its ID as `run` and its test set as `test_set`:

| Line | Meaning |
|---|---|
| `a quality run begins` | With its reason and the number of questions |
| `a quality run is complete` | With `outcome`: `met` when all targets are met, otherwise `missed` |
| `a quality run has failed` | It could not ask, for the reason in `error`, and says nothing about the quality. The next one takes place in the next night |

`a question of a test set has no answer` says that K05 has taken a question and could not answer it, which counts as a result. This line has the run of the question.

The unit measures how the last completed run of every test set went, for the alerts of [k15-metrics](../k15-metrics/README.md) and the dashboard `quality` of [k15-dashboards](../k15-dashboards/README.md). It looks once a minute; when it cannot see its runs, it reports nothing about them.

| Measurement, after `mycelvion.k15.` | Meaning |
|---|---|
| `quality.share`, `quality.faults`, `quality.latency` | The values: shares of questions, numbers of faults, 95th percentiles of times |
| `quality.met` | 1 for every pilot target of today that the run meets, otherwise 0 |
| `quality.age` | Time since the end of that run. Without a completed one it counts from the beginning of the first run |

| Notice in the health report | Meaning |
|---|---|
| `events` | The event transport is not connected |
| `events of quality runs` | Events wait because the event transport does not take them, so K14 and K21 have not heard yet what has got worse |

| What does not answer | What the unit does |
|---|---|
| K02, K05, K13 | The run that takes place fails |
| K02, K03, K13 | Nobody sees or starts a run: requests are refused |
| Database | No run begins, the one that takes place fails, and the unit is not ready |
| Event transport | Runs go on; their events wait in the database |

When the unit ends during a run, the run ends as `failed` with `k15.unavailable.interrupted`. When it is killed, another instance or the next start says so ten minutes later; until then no run begins.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K03 decides who sees the runs of an area (`quality.read`) and who starts one (`quality.manage`). Somebody from another area gets the same answer as for a run or a test set that does not exist.
- The unit keeps no text of a question or an answer: only the names of cases and test people, what was wrong, times, and the runs under which K13 and the traces know the questions. It deletes them after 13 months.
- Test people are people of the installation without an employee behind them. The unit asks as nobody else, and K03 and K09 decide about them as about everybody.
- The configuration has the expected answers, so whoever may read it can read what is hidden from others. Take facts for test sets that are good for nothing else.
- An event about a regression has numbers and the name of the test set, never what an answer revealed.
