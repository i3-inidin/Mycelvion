# k05-assistant

## Purpose

Answers questions of people and agents from sources it has checked. Design: [HLD](../../docs/components/K05-assistant/hld.md), [LLD](../../docs/components/K05-assistant/lld.md).

Built are the conversations (begin, list, read, delete, retention, legal holds), the questions of people with their answers, as one document or as a stream, the preferences of people and what they want to be remembered, their feedback, and what people can ask for their data: to get all their conversations, and to have them erased. Questions of agents are not built; their operations answer `k05.unavailable.not_built`.

| Package | What it does |
|---|---|
| `src/domain/answers` | What the assistant answers, and what of it a conversation keeps |
| `src/domain/asking` | The way of a question to its answer, and its end in the evidence chain |
| `src/domain/line` | Places for answers in work, and the line in front of them |
| `src/domain/conversations` | What a conversation is and whom it belongs to |
| `src/domain/endings` | When and how the content of a conversation goes |
| `src/domain/deletions` | What goes from kept answers when nobody can cite any more what they rest on, what is held back because K09 does not know it, and the comparison with K09 that finds both |
| `src/domain/later` | What another component can also take later |
| `src/domain/planning` | What a question means: the full question, search queries, task, data class, question class, and what the person wants to be remembered |
| `src/domain/searching`, `src/domain/passages` | The evidence for a plan, from several searches |
| `src/domain/composing` | A model writes an answer from the evidence; the draft is read while it is written |
| `src/domain/checking` | What of a draft counts: released sources, support, contradictions, or the reason for no answer |
| `src/domain/preferences` | What a person has said about the form of answers, and the memory that has it |
| `src/domain/rating` | What a person thinks of an answer |
| `src/domain/models` | What an order to a model says, and where in it every text has its place |
| `src/domain/protection` | The highest of several data classes |
| `src/domain/parallel` | Several things at the same time that are only of use together |
| `src/adapters/knowledge`, `src/adapters/models` | Questions to K09, what it has deleted and what can still be cited, and orders to K10 |
| `src/adapters/experience` | Preferences from K12, and for it what is to be remembered, records of runs and ratings |
| `src/adapters/failures` | What a failed call means for an answer |
| `src/adapters/postgres` | Conversations in the database, sealed |
| `src/adapters/journal` | Entries of the evidence chain |
| `src/adapters/announcements` | Events for K12 and K15, through the outbox |
| `src/adapters/reports` | Measurements, and a log line for what did not work |
| `src/adapters/requests` | What K17 asks for people: conversations for an access request, and erasure |
| `src/api` | The operations of the contract |
| `tests/standin` | Stand-ins for the components that K05 asks, for tests only |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k05.assistant.v1` | 0.9 | provided |
| `k05.events.v1` | 0.4 | published, except `k05.step.refused`, which comes with the questions of agents |
| `k09.retrieval.v1` | 0.21 | called: evidence, deletions, what can still be cited |
| `k09.events.v1` | 0.4 | followed: statements that have ended with an original, and every change of a statement |
| `k10.model.v1` | 0.7 | called: plans, answers, checks |
| `k12.experience.v1` | 0.7 | called: preferences, what is to be remembered, records of runs, feedback |
| `k15.telemetry.v1` | 0.19 | reported: the measurements `answers.duration`, `answers.first_claim` and `answers.late`, for which K15 has an alert and a dashboard, besides what every unit reports |
| `k17.privacy.v1`, `k17.events.v1`, `k17.holders.v1` | 0.11, 0.4, 0.7 | legal holds and requests of people, through [go-privacy](../../libs/go-privacy/README.md) |
| `k02.identity.v1`, `k03.decision.v1` (data classes), `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K03, K13, K14, K18 and a PostgreSQL database. It also starts without K09, K10, K12 and K17: then it answers no question, knows no preferences, destroys no content, and carries out no request of a person.

## Test

`go test ./...` in this directory. The tests need Docker for a real PostgreSQL server ([go-store](../../libs/go-store/README.md)); the other components are stand-ins that keep their contracts and fail as a test wants. Most tests of the unit run side by side; one that stops the server, or in which a part has only a few seconds, runs alone.

## Configuration

Settings have the prefix `MYCELVION_K05_`. Besides those of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)):

| Setting | Default | Meaning |
|---|---|---|
| `K09_ADDRESS`, `K10_ADDRESS`, `K12_ADDRESS`, `K17_ADDRESS` | – | Addresses of K09, K10, K12 and K17 |
| `QUESTIONS` | 50 | Questions that a conversation takes, 1 to 200 |
| `ANSWERS` | 32 | Answers in work at a time, 1 to 500 |
| `WAITING` | 64 | Questions that wait for one of these places, 0 to 5,000; further ones get `k05.unavailable.overloaded` |
| `ANSWER_TIME` | 1m | Time for one answer, from the moment it has its place, 15s to 5m |
| `RETENTION_DAYS` | 30 | Days that a conversation stays after its last question, 1 to 365 |
| `DELETION_PAUSE` | 1m | Time between two rounds that delete what is due, and between two questions to K09 for its deletions, up to 1h |
| `COMPARISON_PAUSE` | 1h | Time between two comparisons of everything that kept answers cite with K09, up to 24h; the first one is at the start, and one that has failed is tried again after `DELETION_PAUSE` |

## Operations

**Update.** The version that holds back claims (`k05.assistant.v1` 0.9) comes after those it depends on: K13 first, because it refuses entries with changes that it does not know; then K09 with `POST /v1/references`, without which no comparison ends; then K01 with its page, because an older page cannot show an answer of which every claim is held back; then K05. As long as older instances of K05 run beside new ones, they give out what the new ones hold back.

Health as in every unit; `GET /v1/health` tells K15 whether the instance that answers is `ready`, `degraded` or `halted`, without the reasons. One log line per request, without content. Nothing says who has asked.

| Measurement `mycelvion.k05.…` | Meaning |
|---|---|
| `answers.duration` (`question_class`, `outcome`), `answers.first_claim` (`question_class`) | Time until the answer, and until its first checked claim; the class is `unknown` for a question that did not get a plan |
| `answers.steps` (`kind`, `question_class`) | Time of `planning`, `retrieval`, `composition` and `verification`; the last one is the time that the checks take after the draft is complete |
| `answers.late` (`kind`, `question_class`) | Answers that took longer than the targets of ADR-0040, `first_claim` or `complete` |
| `claims.dropped` (`kind`) | Claims of a draft that do not count: `invented`, `unsupported`, `partial`, `outranked`, `disclaimed` (the draft says itself that the passages do not answer the question) |
| `answers.abstained` (`kind`) | Abstentions by their reason |
| `answers.impossible` (`kind`, `code`) | Questions without an answer because something did not work: what was missing, and the error code of its cause |
| `preferences.unread` (`code`) | Answers without the preferences of their person, by the error code of the cause |
| `instructions.handled` (`kind`) | What people want to be remembered, by what came of it: `stored`, `full`, `failed`, `not_here`, `unclear` |
| `questions.waiting` | Questions in line |
| `questions.lost` | Questions whose instance has died and that the unit has ended with `k05.internal.lost`. Two instances can both count the same question; the evidence chain has one end |
| `conversations.ended` | Ended conversations whose content is still there; legal holds count too |
| `data-requests.waiting` (`kind`), `data-requests.confirmed` (`kind`, `outcome`) | Requests of people that K17 waits for, and what it was told |

| Sign | Meaning | What to do |
|---|---|---|
| Not ready: `catalogues` | K03 has not yet said which data classes there are; without them no text goes to a model | Look at K03 |
| Log line `a question has no answer, because a part does not work` | The person has got an answer that says what is missing; the line has the error and its code | Look at the component in the code |
| Log line `an answer does without the preferences of the person` | K12 is down, not built or too slow; the answer says `memory: unavailable` | Look at the component in the code |
| Log line `K12 has not stored what a person wants to be remembered` | K12 is down, not built, too slow or refuses it; the answer says `failed`, and the unit does not try again later | Look at the component in the code |
| Notice `run records` | K12 does not take the records of runs for now; the answers go out all the same, but nobody can rate them | Look at the component in the notice; the records are sent again |
| Log line `K12 has no record of a run, so it takes no feedback about the answer` | K12 is not built, was away for longer than the token of the person was valid, or has refused the record | Look at the component in the code |
| Log line `K12 has taken a rating, but there is no event for it` | The rating counts, but K15 does not hear of it | Look at the database |
| Notice `events of answers` | The event transport does not take the events; they wait in the outbox | Look at the event transport |
| Not ready: `evidence of ended conversations` | The unit reads from K13 which conversations have ended, in case the database was restored; until then every call gets `k05.halted.evidence` | Look at K13 |
| Notice `ended conversations` | The content of ended conversations stays, because K17 does not say whether a legal hold covers it, or because the end could not be proven | Look at K17 and K13; the unit tries again by itself |
| Notice `deletions of K09` | Kept answers can still have claims that rest on something K09 has deleted: K09 does not say what it has deleted, or the change cannot be proven or stored | Look at the component in the notice; the unit goes on by itself where it has stopped. If the notice counts answers that cannot be changed, the reason is with them; the unit tries them again after a growing pause, up to an hour |
| Notice `comparison with K09` | The unit has not finished its first comparison since the start, e.g. because of a halt, or could not compare everything that kept answers cite with K09, or could not change some answers. An answer can still rest on a statement whose end nobody has told the unit | Look at the component in the notice; the comparison begins again by itself. If the notice counts answers that cannot be changed, the reason is with them, e.g. a key that K18 does not open; the unit tries them again after a growing pause |
| Notice `sources unknown to K09` | Kept answers cite originals or statements that K09 does not know. The unit holds back what rests on them and says so in the answer; nothing is lost | Was K09 restored or started with an empty database? Restore a backup that has what is missing. Reading the sources again does not help, because every original gets a new ID then; what is held back stays so until its conversation ends. The next comparison gives back what K09 knows again |
| Notice `data requests` | What K17 asks for people waits: K17 or K13 does not answer, or there is a halt; the notice has the reason | Look at the component in it; the unit tries again by itself |
| Log line `the database had conversations that have ended` | A restored database had conversations that were deleted later; they are gone again | Nothing |
| Notice `lost questions` | Questions whose instance has died have no end in the evidence chain for now; answers go on. K13 or the database does not answer, or the chain has a question or an end that another unit has written: then the notice says `this unit may not write the type` and names the entry | Look at the component in the notice; the unit tries again every 5 minutes. A foreign entry is a security incident and does not end by itself: [what to do](../k13-acceptor/README.md#operations) |
| Log line `a question that seemed to have no end has one` | An instance was very slow, or the clock of K13 was set back | Nothing, unless it comes again and again: then look at the clock of K13 |
| Notice `lost questions` with `the clock of the database has gone back` | The clock was ahead before, or is behind now. The unit reads the questions of the last day again at its next look, so none stays without its end | Nothing after a correction: the notice ends with the next look, within 5 minutes. If it comes again, look at the clock |
| Counter `questions.lost` and log line `a question had no end, because its instance has died` | An instance of the unit has ended without its usual stop while it answered, e.g. for lack of memory. Nobody got these answers; the evidence chain now says so with `k05.internal.lost`, in the run that the line names | Look at why the instance has ended |

## Security notes

- A conversation belongs to one person in one area. Nobody else finds it, no administrator and no agent; there is no operation that reads it for others.
- Questions, answers and titles are sealed with a data key for each conversation, which K18 wraps (`k05.data`). In the clear are pseudonym, area, channel, language, data classes, times and the IDs of the originals that were cited.
- The text of sources is never stored.
- What the assistant wants from a model is a constant of the program (`models.Instruction`). The words of the person are the last message; everything that others have written, earlier answers included, is context that K10 marks as data. The models get no tools.
- A question is in the evidence chain before anything happens with it, and so is its end before the answer goes out, whatever the end is. The entries have hashes, references and classes, never a text.
- The preferences of a person come from K12 with the token of that person, and only the model that writes gets them, as words of the person. In the evidence chain are the IDs of the entries.
- Only quotes from a question go into the memory of its person, and only if the person has written it, as far as the request shows that: nothing from MCP, REST or somebody who acts for the person. The answer shows what was stored.
- An agent gets no answer yet: its step token has to be checked and used up first.
- Nothing that a model writes goes out unchecked. A claim needs passages that K09 released for this question, and a second model that sees nothing but the claim and those passages has to find it in them.
- What rests on a deleted original or on a statement that is not in force any more goes from every kept answer, with an entry in the evidence chain that names it, the reason and the number of claims. What K09 does not say anything about is never taken for in force.
- Only K17 gets the conversations of somebody, for an access request that it has announced with an event, and they leave the unit in the moment in which it asks. An erasure takes all conversations of a person; the entry in the evidence chain names the request and not the person.
- The content of an ended conversation goes only when K17 has said that no legal hold covers the person, and only after an entry in the evidence chain.
