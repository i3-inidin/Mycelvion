# k05-assistant

## Purpose

Answers questions of people and agents from sources it has checked. Design: [HLD](../../docs/components/K05-assistant/hld.md), [LLD](../../docs/components/K05-assistant/lld.md).

Built are the conversations: begin, list, read, delete, retention and legal holds. The way of a question to its checked answer exists, but no operation uses it yet: the other operations answer `k05.unavailable.not_built`.

| Package | What it does |
|---|---|
| `src/domain/answers` | What the assistant answers, and what of it a conversation keeps |
| `src/domain/asking` | The way of a question to its answer, and its end in the evidence chain |
| `src/domain/line` | Places for answers in work, and the line in front of them |
| `src/domain/conversations` | What a conversation is and whom it belongs to |
| `src/domain/endings` | When and how the content of a conversation goes |
| `src/domain/planning` | What a question means: the full question, search queries, task, data class, question class |
| `src/domain/searching`, `src/domain/passages` | The evidence for a plan, from several searches |
| `src/domain/composing` | A model writes an answer from the evidence; the draft is read while it is written |
| `src/domain/checking` | What of a draft counts: released sources, support, contradictions, or the reason for no answer |
| `src/domain/models` | What an order to a model says, and where in it every text has its place |
| `src/domain/protection` | The highest of several data classes |
| `src/domain/parallel` | Several things at the same time that are only of use together |
| `src/adapters/knowledge`, `src/adapters/models` | Questions to K09 and orders to K10 |
| `src/adapters/failures` | What a failed call means for an answer |
| `src/adapters/postgres` | Conversations in the database, sealed |
| `src/adapters/journal` | Entries of the evidence chain |
| `src/adapters/announcements` | Events for K12 and K15, through the outbox |
| `src/adapters/privacy` | Questions to K17 |
| `src/adapters/schedule` | Work that no request asks for |
| `src/api` | The operations of the contract |
| `tests/standin` | Stand-ins for the components that K05 asks, for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k05.assistant.v1` | 0.5 | provided |
| `k05.events.v1` | 0.2 | published |
| `k09.retrieval.v1` | 0.12 | called: evidence |
| `k10.model.v1` | 0.4 | called: plans, answers, checks |
| `k17.privacy.v1` | 0.4 | called: legal holds |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13, K14, K18 and a PostgreSQL database. It also starts without K17, and then destroys no content.

## Test

`go test ./...` in this directory. The tests need Docker for a real PostgreSQL server ([go-store](../../libs/go-store/README.md)); the other components are stand-ins that keep their contracts and fail as a test wants.

## Configuration

Settings have the prefix `MYCELVION_K05_`. Besides those of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)):

| Setting | Default | Meaning |
|---|---|---|
| `K17_ADDRESS` | – | Address of K17 |
| `QUESTIONS` | 50 | Questions that a conversation takes, 1 to 200 |
| `RETENTION_DAYS` | 30 | Days that a conversation stays after its last question, 1 to 365 |
| `DELETION_PAUSE` | 1m | Time between two rounds that delete what is due, up to 1h |

## Operations

Health as in every unit. One log line per request, without content.

| Sign | Meaning | What to do |
|---|---|---|
| Notice `events of answers` | The event transport does not take the events; they wait in the outbox | Look at the event transport |
| Not ready: `evidence of ended conversations` | The unit reads from K13 which conversations have ended, in case the database was restored; until then every call gets `k05.halted.evidence` | Look at K13 |
| Notice `ended conversations` | The content of ended conversations stays, because K17 does not say whether a legal hold covers it, or because the end could not be proven | Look at K17 and K13; the unit tries again by itself |
| `mycelvion.k05.conversations.ended` | Ended conversations whose content is still there; legal holds count too | Nothing, unless there is a notice |
| Log line `the database had conversations that have ended` | A restored database had conversations that were deleted later; they are gone again | Nothing |

## Security notes

- A conversation belongs to one person in one area. Nobody else finds it, no administrator and no agent; there is no operation that reads it for others.
- Questions, answers and titles are sealed with a data key for each conversation, which K18 wraps (`k05.data`). In the clear are pseudonym, area, channel, language, data classes, times and the IDs of the originals that were cited.
- The text of sources is never stored.
- What the assistant wants from a model is a constant of the program (`models.Instruction`). The words of the person are the last message; everything that others have written, earlier answers included, is context that K10 marks as data. The models get no tools.
- Nothing that a model writes goes out unchecked. A claim needs passages that K09 released for this question, and a second model that sees nothing but the claim and those passages has to find it in them.
- The content of an ended conversation goes only when K17 has said that no legal hold covers the person, and only after an entry in the evidence chain.
