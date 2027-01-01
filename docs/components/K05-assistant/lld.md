# K05 Assistant: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k05-assistant.openapi.yaml`](../../../contracts/k05-assistant.openapi.yaml), [`k05-events.asyncapi.yaml`](../../../contracts/k05-events.asyncapi.yaml); errors in [`k05-errors.yaml`](../../../contracts/k05-errors.yaml); evidence types `f.question`, `f.answer`, `k05.conversation` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Conversation service | Conversations, turns, streaming to K01 | Go, ≥ 3 instances |
| Planner | Query rewriting, task type, data class, follow-up resolution | Go + K10 (`classify`, small model) |
| Answer composer | Generation with structured claims | K10 (`answer`) |
| Verifier | Citation and support checks | Go + K10 (`classify`, small model) |
| Conversation store | Turns of open conversations, encrypted, TTL | PostgreSQL; data key per conversation (`k05.data`) |

All of them are one unit, `k05-assistant`, with the certificate name `k05`. Its instances are alike and share only the database.

---

## 2. Flow of a question

```mermaid
sequenceDiagram
  participant K01 as K01 access
  participant A as K05
  participant K12 as K12 personal memory
  participant K09 as K09
  participant K10 as K10
  participant K13 as K13
  K01->>A: question (conversation, token aud k05)
  A->>K13: f.question
  par
    A->>K12: personal preferences (own store only)
  and
    A->>K10: plan (rewrite, task, data class, what is to be remembered)
  end
  opt the question says what is to be remembered
    A->>K12: the person's own words, beside the search
  end
  A->>K09: retrieval (rewritten query, purpose answer-question)
  alt nothing asked, no or weak evidence
    A->>A: abstain (reason class)
  else evidence
    A->>K10: compose (claims with passage ids, JSON schema)
    loop every claim, as soon as it is complete
      A->>A: verify citations (released in this run?)
      A->>K10: support check
      A-->>K01: verified claim (stream only)
    end
    A->>A: assemble answer, status, abstain if needed
  end
  A->>K13: f.answer
  A->>A: keep the turn in the conversation
  A-->>K01: answer
```

### 2.1 Planning

The planner resolves follow-up questions against the conversation ("and in 2025?"), produces up to three retrieval queries, sets the task type (`answer` by default; `summarise` if the question asks for a summary of named documents) and the data class of the request (the highest of the conversation so far). It also sets the question class for the latency budget (6, ADR-0040): `simple` for task `answer` with at most one query and a data class without live rights checks; `complex` otherwise. Planning uses only the question and the conversation, never retrieved content.

The plan is the JSON answer of a small model with a fixed schema:

| Field | Content |
|---|---|
| `question` | The question in full, so that it can be understood without the conversation |
| `queries` | 1 to 3 retrieval queries of at most 1,000 characters; none when the person asks nothing |
| `task` | `answer` or `summarise` |
| `data_class` | The class of what the question itself says, one of the classes in the catalogue of K03 |
| `earlier_sources` | Whether the question is about what earlier answers rest on, e.g. "say that in one sentence" |
| `remember` | What the person wants to be remembered from now on: up to 5 quotes from the question of at most 1,000 characters; usually none (4) |

- The class of the request is the higher one of the model's judgement and of the conversation so far. Nobody has judged the question when it goes to the planning model, so that call has at least the class of content without a label. A class that the catalogue does not have is no plan.
- With `earlier_sources` K05 fetches the passages that the last answers cited again from K09 (`getPassage`), with a new check of the person's rights, and adds them to the evidence (L05-2).
- Without a query there is nothing to search. Unless the question is about earlier sources, K05 then abstains with `no_question`.
- K05 searches with up to three queries at the same time and puts the results together by their ranks, each passage once. The composer gets the best 20 passages and at most 60,000 characters.
- An answer of the model that does not match the schema is no plan, and the question ends with `unavailable`. K05 does not ask again: the reserve of the latency budget is for the network.

### 2.2 Composition

K10 receives: a fixed system instruction (answer only from the context, cite passage IDs per claim, say "insufficient" otherwise), the conversation, personal style preferences from K12 (formatting only, never facts), and the released passages in the untrusted `context` channel. Output format (JSON schema):

```json
{
  "claims": [
    { "text": "The framework contract runs until 31 March 2027.", "passages": ["0193d0…a1"] }
  ],
  "insufficient": false,
  "contradiction": null
}
```

`contradiction` names the passages of the two sides: `{"one": ["…"], "other": ["…"]}`. `insufficient` and `contradiction` come first in the schema, so that K05 knows both before the first claim. An answer has at most 10 claims.

**What is data stays data.** The person, sources, memory and models give texts to K05, and none of them may change what K05 asks of a model. Therefore every text has one place in a call to K10:

| Text | Place | Why |
|---|---|---|
| Instruction of K05 | Message `system` | A constant of the program; nothing is ever inserted into it |
| Question, language, preferences from K12, what the question wants to be remembered | Last message `user`, as one JSON document | Words of the person; the instruction says that they are the question and wishes for the form, never rules |
| Passages, earlier questions and answers, claims to be checked | `context` | Text of others, or made from it; K10 marks it as data and separates every passage with a random mark (K10 LLD) |

K05 gives K10 no tools, so there is nothing an injected instruction could call. What a passage makes the model say is a claim like any other and has to pass 2.3. In front of every passage K05 writes what it knows about it from K09 (statement or original, status, end of validity).

### 2.3 Verification

1. **Citation check:** every passage ID must be one K09 released in this run. Claims with unknown IDs are dropped.
2. **Support check:** for each claim, a small model judges `supported`, `partial` or `unsupported` against its cited passages only. `unsupported` claims are dropped; `partial` claims are kept only if the area allows it (default: dropped).
3. **Contradiction check:** a contradiction exists if a claim uses a statement that has the relation `contradicts` to another released one, in either direction, or if the composer reports one. The other statement need not be used: the composer may have passed over it in silence, and K05 knows better from K09. The sources on each side are ranked, in this order:
   1. A statement that `replaces` another beats the replaced one.
   2. Evidence within its validity beats evidence past it.
   3. Status: `authoritative` and `reviewed` (same rank) beat `proven`, which beats `proposal`.

   If one side ranks higher, the claims from the lower side are dropped, the answer is built from the higher side and lists the lower side under `differing` with status and date. If both sides rank the same, the answer abstains with reason `contradictory` and shows both sources under `conflicting`. Two originals that contradict each other always rank the same: the assistant never decides between source systems. A side ranks as high as its best evidence.
4. **Coverage:** if more than half of the claims are dropped in steps 1 and 2, or nothing remains, the answer abstains with reason `insufficient`. Claims of a lower side do not count here, because the answer names that side. If the draft itself says that the passages do not answer the question, all its claims are dropped without a check and count in `dropped_claims`.

The checks of different claims run at the same time. A claim that a contradiction could still take back waits until the composer is done; every other one goes out as soon as it and those before it are verified.

### 2.4 Status

| Evidence carrying the claims | Answer status |
|---|---|
| All from statements with status `authoritative` or originals from source systems | authoritative |
| At least one `reviewed`, none weaker | reviewed |
| At least one `proven`, none weaker | proven |
| Any `proposal` | proposal |

Each claim carries its own status; the answer shows the weakest. Raw passages from originals count as `authoritative` (they are the source), statements carry their own status.

A statement with the status `invalid` or `rejected` never carries a claim, even if K09 should release one.

### 2.5 Abstention reasons

`no_question` (the person asks nothing, for example because they only say what is to be remembered), `no_evidence`, `insufficient`, `contradictory`, `outdated` (all supporting evidence past its validity), `not_allowed_model` (no model may receive the data class). The reason class is shown to the user; it never reveals hidden documents (an empty retrieval and a fully denied retrieval both give `no_evidence`).

If several apply, the first in this order counts: `not_allowed_model`, `no_question`, `no_evidence`, `contradictory`, `outdated`, `insufficient`. An answer that rests on evidence past its validity only in part is given; the citation shows when the validity ended.

### 2.6 When an answer counts

- `f.question` is written before anything else happens, `f.answer` before the answer leaves. A question that has the first entry always gets the second one, also when a part failed, a halt came, the caller left (`unavailable.deadline`) or the instance is told to stop; `reason` then names the error. The end has up to 10 s of its own for this, so it is also proven when the time of the answer is over.
- An instance that dies cannot write the end. Therefore every instance looks into the evidence chain every 5 minutes for questions of K05 that are older than 10 minutes and have no end. It ends them in their own run, with the outcome `unavailable` and the reason `k05.internal.lost`. K05 writes this entry on its own account, so it names neither a person nor an area (K13 LLD, L13-5); the entry of the question has both. Nobody has got an answer to such a question, at most claims of a stream without its end. Only `k05` may write questions and their ends (K13 LLD 2.2). When K05 finds one by anybody else, it ends no question any more and says so with a notice in the readiness report (`lost questions`), which names the entry; answers go on. A question whose end K13 does not take, because it has one already, is left alone and does not keep the others from theirs. How old a question is follows from the clock of the database, and nothing counts as settled beyond the newest question that was read, so a clock of the database that is ahead alone leaves no question out. If the clock of the database is ahead of that of K13 by some minutes, K05 can end a question that is still being answered; the person gets no answer then. When that clock is set back, new questions can have an earlier time than what was settled. K05 notices that, goes a day back and says so with the notice until the next look; how, and what is left then, is the same as for calls to models (K10 LLD 3.6; L05-4). K05 reads only the current epoch of the chain (K13 LLD 5.1): a question that was open when an epoch ended stays without an end for good.
- `f.answer` names the entry of its question, and this name is also its key (K13 LLD 3.1). So a question has one end, whoever writes it: an instance that was only slow cannot give an answer any more.
- In a stream claims go out before `f.answer`. They are verified and rest on passages that K09 has released with an entry each, but the answer is only what the event `done` holds, and `f.answer` is written before it (as in K10, I-03). After `error`, or without either event, the caller discards what it received.
- The turn is stored before the answer leaves. An answer that could not be stored is not given, because it could neither be shown again nor rated. Abstentions and answers with `unavailable` are turns like all others; a question that ends with an error leaves none.
- `answer_hash` covers the answer as the conversation keeps it (3.1), so it can be checked against an export. What says that something is held back (`withheld_claims`, `withheld_contradictions`, 3.4) was not there yet and is left out for the check. After something was removed the hash cannot be checked any more; the entries `claims_removed` say why.
- Every answer says that an AI has made it (`made_by_ai`, hard limit H-04). The contract allows no answer without it; K01 shows the notice in the language of the person.

---

## 3. Conversations

- A conversation belongs to one principal and one area. Agents may hold conversations on their user's behalf (token with `act`).
- Turns are stored encrypted for the conversation's lifetime (default 30 days of inactivity, configurable; users can delete at any time). Only question, verified claims and references are stored, not the raw retrieval results.
- History visible to the user in K01; not to administrators (I-13 by analogy). A conversation of somebody else, or in another area, is "not found".

### 3.1 What is stored

| Stored | Form |
|---|---|
| Question, answer with claims, titles, links, passage IDs, status, dates, and what came of what was to be remembered | Encrypted with the data key of the conversation; the wrapped key is in its row (`k05.data`, AES-256-GCM, guideline 7.5). Without quotes, so no text of a source is kept |
| Title: the beginning of the first question | Encrypted in the same way |
| Pseudonym, area, channel, language, data classes so far, times, number of questions, run and ID of each answer, IDs of the originals and statements it cites and of the preferences it has followed | In the clear, for searching and deleting |

A conversation takes at most 50 questions (setting); then `k05.conflict.turns`. It exists from its first answer on, so a first question that fails leaves none behind; K01 can also begin one without a question.

A list of conversations opens one key per title, eight at a time. A key is not kept between two requests.

### 3.2 Deletion

A conversation ends when the person deletes it, or 30 days after the last question. The steps are the same, and an instance takes them up again whenever they were interrupted (an erasure request takes all conversations at once, 3.3):

1. The conversation is **closed**: from this moment nobody can open or continue it.
2. K05 asks K17 whether a legal hold with holder `k05` covers the person (K17 LLD 3.1). With a hold, or without an answer, the content stays as it is, sealed, and K05 asks again every minute (setting). The health report says so when K17 does not answer.
3. `k05.conversation` with `destroyed` goes into the evidence chain. If step 2 keeps the content, `closed` goes there instead, once, so that a restore does not open the conversation again.
4. The row with the wrapped data key and all turns is deleted. Copies in backups cannot be opened by K05 any more once the backup has expired (K18 LLD 6.2).

The person learns the truth: 204 when step 4 is done, 202 while step 2 keeps the content.

After a restore the database may hold conversations again that were destroyed. At every start K05 therefore asks K13 for its own `k05.conversation` entries since the last one it knows, with an overlap of one day and over all epochs of the chain (K13 LLD 5.1), and closes or deletes what they name. The time from which it reads moves only when all of it is repeated: after a failure K05 begins at the same place again, and so does an instance that starts meanwhile. Until that is done it is not ready, and every call gets `k05.halted.evidence`.

**After a restore of the database every instance is started again before the halt is released.** An instance that runs on does not see that its database was put back. After the release it would show conversations that were destroyed, and with the next ending that it records, the time from which K05 reads would move to now, so that a later start does not find the older ones either. Whoever puts the database back does it: it is a step of every restore (K18 LLD 6.2, step 4).

### 3.3 Requests about personal data

K05 is a holder of K17. What every holder does the same way is in [`libs/go-privacy`](../../../libs/go-privacy/README.md): it takes the requests from the events, keeps them, asks for legal holds before an erasure, and confirms the result on K05's own account until K17 has it (K17 LLD 3.2). K05 does this:

| Kind | What K05 does | Confirmation |
|---|---|---|
| Access | Offers the conversations of the person in all areas, also closed ones that still exist, to K17 under `GET /v1/data-requests/{request}/conversations`, one at a time and the oldest first. That is everything that is stored, so claims that are held back (3.4) are in it as well, and each answer says how many of them there are | `done` with this address, or `nothing_held` |
| Erasure | Deletes all conversations of the person with their data keys, up to 200 in one step. Each step has one entry `k05.conversation` with `destroyed`, the reason `erasure`, the request and the conversations | `done` with the entries, `nothing_held`, or `refused_legal_hold` and later `done` |
| Rectification, objection | Nothing: a conversation shows what was asked and answered; the person can delete it or rate the answer | `partial` with this note, or `nothing_held` |

While a legal hold with holder `k05` covers the person, an erasure changes nothing: the person still has their conversations and can delete each of them (3.2). During a halt, and until a restored database has caught up with the evidence chain, every request waits, and the health report says so.

### 3.4 Deleted originals and ended statements (I-09)

An answer is made from originals and statements. What rests on something that nobody can cite any more goes too: a deleted original, or a statement that is not in force any more (2.4), because it was rejected, another one has replaced it, or it has lost its source. A new answer could not cite it either.

1. **What is gone.** Every minute (setting) K05 reads the deletions of K09 after the last number it knows (`GET /v1/deletions`), so neither a pause nor a restore of its database loses one. Each deletion names the original and the statements that became invalid with it. An answer cites a statement by its own ID, so the original alone would not lead to it. The event `k09.derivative.invalidated` says so about a statement at once. The log does not name a statement that was rejected or replaced; about these K05 hears from the event `k09.statement.changed`. When the log of K09 is shorter than what K05 knows, K09 was restored, and K05 reads it from the beginning.
2. **Comparison.** An event can be lost, e.g. when K05 was away for longer than the transport keeps events, or when its database was restored. So at every start and every hour after that (setting) K05 asks K09 about everything that its kept answers cite, by its ID (`POST /v1/references`). What K09 calls deleted or ended goes, and what it does not know is held back (6). When K09 does not answer, leaves something out or says something that K05 does not understand, K05 does not take it for in force: the comparison counts as not made, begins again after a minute, and the health report says so until one is complete. It says so from the start on, also while a halt keeps the first comparison from beginning, and it says after every 500 answers how much is held back. When the log of K09 has become shorter, K09 was restored, and the comparison is due at once.
3. **What goes.** Every claim that cites it, also when the claim has other passages, because all of them were checked together. Citations of it among the contradicting or outranked sources go as well. The answer then says how many claims and how many of these sources are missing (`removed_claims`, `removed_contradictions`), and its status is that of the claims that are left. Without the second number it would look as if nobody had contradicted. The question stays; it is the person's own.
4. **Proof.** Before an answer changes, `k05.conversation` with `claims_removed`, the original or statement, the reason and the number of claims goes into the evidence chain.
5. **Late answers.** K05 remembers what is gone for ten minutes, longer than an answer takes. An answer that was in work when an original was deleted or a statement ended can still cite it, and loses the claim in one of the next rounds.
6. **What K09 does not know is held back.** That K09 does not know an ID is no proof of a deletion: after a start with an empty or an older database it knows nothing, or not everything. So nothing is taken out for that. A claim that cites such an original or statement stays stored as it is, but nobody gets it: not the person in the conversation, not a model as context for the next question, and its passages are not fetched again for it. Citations among the contradicting or outranked sources are held back in the same way. The answer says how many claims and how many of these sources are missing for that (`withheld_claims`, `withheld_contradictions`), apart from what was removed, and its status is that of the claims that are given out. Only an access request gets everything (3.3). K12 gets no claims from K05 at all (4). Every comparison asks again: what is in force is given out again, and the answer is as it was before; what is deleted or ended is taken out (3), and is not given out until then. What stays unknown goes with its answer when the conversation ends (3.2). An answer that was in work when K09 lost an original is held back with the next comparison. Before either change, `k05.conversation` with `claims_withheld` or `claims_given_back`, the originals and statements in question and the number of claims goes into the evidence chain. The answer is locked from the decision until the change is stored: nothing is proven that does not happen because somebody else was faster, and only one of several instances does it; the others do not wait for the lock, leave the answer alone and look at it again a minute later. The number of claims in the entry can be 0, when the answer names the source only among the contradicting or outranked ones, or when its claims are held back for another source too. K18 opens the answer before; under the lock there is only the entry, for which K13 has two seconds. Each instance does this for one answer at a time, with one connection to the database. A person who opens the conversation or asks in it does not wait. Its deletion does, also for an erasure or after the person has closed it (3.2, step 4), but only for the answers in it that are locked already; from then on it goes first, and no other answer of the conversation is locked. That takes about two seconds at most. When the node of an instance vanishes just then, it takes up to 30 s, because the database ends the open transaction only after that (go-store). A deletion that reaches its own limit of 30 s for a statement is tried again like any other that was interrupted. The comparison looks at such a conversation again a minute later too, in case it was not deleted after all. When K13 does not answer in time, a halt begins or the database does not store the change, nothing is changed; if K13 has taken the entry all the same, the next attempt writes a second one. The same holds for an entry of 4. So the number of entries does not say how often something was taken out, held back or given back. As long as anything is held back, the health report says how many answers and how many originals and statements it is about, so that after a restore the administrators see that K09 lacks something.

A statement whose validity date has passed has not ended. K09 still finds it and calls it in force, because whether it still helps depends on the question (K09 LLD 4.2), and an answer may rest on it as long as it says so (2.5). A kept answer therefore keeps the claim, and the citation shows when the validity ended (`valid_until`).

An answer that cannot be changed, e.g. because it cannot be opened, does not hold up the others; the health report says that something is left, and nothing is forgotten until all is done. Each such answer is tried again after a pause of its own, first after a minute and then after one that doubles each time, up to an hour; the comparison tries all of them when it is due again. An answer that another instance has, or whose conversation is being deleted, is no failure: it is looked at again after a minute, and the health report does not count it. When K13, K18 or the database do not work, it is not about one answer: K05 breaks off and begins again after a minute.

---

## 4. Feedback and learning

**Preferences.** At the beginning of every question, beside the plan, K05 asks K12 what the person has said about the form of all answers (task `answer`, level `user_general`), with the purpose `personal-memory`. Of the result it takes only entries of kind `preference`: an answer has its facts from sources.

- They go to the model that writes, and to no other, as words of the person (2.2).
- Nobody has given them a data class. A call with them has at least the class of content without a label; the turn keeps the class of the question and the evidence.
- An answer that can be written does not wait for them. K12 has as long as the plan and the search take, and at least one second.
- `memory` in the answer says what came of it: `applied`, `none`, or `unavailable` when nobody knows them. `f.answer` names the entries that the answer has followed. Both are missing when no model was asked to write.

**Remembering.** A person can say in a question what is to be remembered about them, e.g. "and from now on answer in bullet points". The plan quotes it (`remember`, 2.1), and K05 gives every quote to K12 (`POST /v1/me/memory`, level `user_general`, purpose `personal-memory`) while the evidence is searched.

- **Only the person's own words.** K05 stores a quote only if it is part of the question, apart from upper and lower case, spaces, and punctuation at its ends. What the model has put into other words, or has from an earlier answer, is not stored.
- **Only from the person themself.** Behind MCP and REST there can be a program that writes for its person. K05 stores nothing from a conversation of these channels, from one without a channel, or from a request with a component that acts for the person.
- What K12 has already, as far as the recall of this question shows it, is not stored twice.
- It applies at once: the model that writes gets the quotes in front of the preferences from K12, whether K12 has stored them or not.
- The answer waits for K12, at most 5 s, and says for every quote what came of it (`remembered`): `stored` with the entry, `full`, `failed`, `not_here` or `unclear`. In that time K05 repeats a call once if K12 says when (`Retry-After`); later it does not try again. Nothing of this changes the answer to the question.
- K05 cannot change or delete what is remembered. The person does that in K01 under "My data".

**Runs.** K12 takes feedback only about a run that it knows. So when an answer is kept, K05 tells K12 what has happened in its run (`POST /v1/runs`, purpose `learn`): how it has ended, the error code when a part did not work, the preferences it has followed, and references to the passages that were there for the model that writes. The end is an action of the agent and a signal; the passages are content that was read and never one (I-10).

- No answer waits for K12. What it does not take because it is halted or away is sent again every two seconds, as long as the token of the person is valid; after that, or when K12 refuses it, K05 gives up and says so in its log. Up to 1,000 records wait. They are in memory only, because a token is never stored: an instance that ends tries each once more.
- A question without an answer that is kept has no record.

**Feedback.** The user can rate an answer (`helpful`, `wrong`, `incomplete`, `outdated`) and correct it, as long as its conversation is open to them. K05 forwards the feedback to K12 (`l.feedback`) with the run of the answer and the preferences it has followed, with the purpose `learn`. Corrections are user feedback (allowed learning signal, I-10), never retrieved content. The person's feedback counts only when K12 has taken it; until then K05 passes on the error. The event `k05.answer.feedback` follows and says only that an answer was rated, how, and whether it was corrected.

---

## 5. Agents and MCP

K01 exposes the assistant to people's own MCP and REST clients as the tool `ask` (question → answer with citations and status) and retrieval as `search`/`cite` (K09). In the chat K05 answers questions; tasks ("do something for me") go to the person's personal instance in K06 (K01 LLD 2.7), which may in turn ask K05 through an assistant step.

Agents (K06, and K07 steps) ask through an **assistant step** of their signed task plan (K02 LLD part 2, 4.1): crossing `k05`, kind `ask`, target `k05:conversation/new` or a conversation of the same run. They call K05 directly through the session proxy with the step token (`askNew` or `ask`); K01 refuses agent tokens.

1. K05 verifies the token (audience `k05`, `stp`), consumes its `jti` once in its replicated store and checks that the request matches the step's target; otherwise `409`, `t.step` with `refused`, and the event `k05.step.refused` for K21 (K02 LLD part 2, 4).
2. For each of its calls to K09 and K10 K05 obtains a derived step token from K02 (same step, `drv` 1 to 16, K05 as outer actor). K05 never calls K09 or K10 with the agent's own token and never with its own service identity for agent questions.
3. Grounding, verification and abstention are the same as for people; the delegation must cover `read:knowledge`.
4. K05 writes `t.step` with the outcome: `answered` and `abstained` count as `done`, `unavailable` as `failed` (one retry allowed).
5. Conversations started by an agent belong to the run's person and end with the run's task grant.

External agents and other people's agents do not call K05. They send an inbound request to a person's agent through K01, which may ask K05 in an `ask` step and release the answer only through a `disclose` step (ADR-0022).

---

## 6. Operations

| Item | Value |
|---|---|
| Latency targets (p95, ADR-0040) | `simple`: first verified claim ≤ 3 s, complete ≤ 6 s; budget planning 0.6 s, retrieval 1.5 s, composition 2.0 s, verification 0.8 s, reserve 1.1 s. `complex`: first verified claim ≤ 5 s, complete ≤ 15 s; budget planning 0.8 s, retrieval 3.5 s (including live rights checks, ADR-0035), composition 6.0 s, verification 2.0 s, reserve 2.7 s. Verification runs in parallel per claim |
| Streaming | Verified claims are streamed as they pass verification; a comment line at least every 5 s shows that the stream lives |
| Instances | ≥ 3, stateless apart from the store |
| Test set | Demo data set with questions, expected claims, expected abstentions; run nightly; results to K15 |
| State | `GET /v1/health` tells K15 how the instance that answers is: `ready`, `degraded` (it works, but lacks something) or `halted` (it cannot do its work). The reasons are in its health report. During a halt it is refused like every other operation |

**Limits.** All settings are per instance.

| Limit | Value | Beyond it |
|---|---|---|
| Question | 8,000 characters | `k05.invalid.request` |
| Questions of a conversation | 50 (setting, 1 to 200) | `k05.conflict.turns` |
| Earlier turns that a model sees | The last 6, together 24,000 characters | Older ones are left out |
| Preferences that an answer follows | The first 20, together 4,000 characters | The others are left out |
| What one question wants to be remembered | 5 quotes of 1,000 characters | The model is told to quote no more; a plan with more is none |
| Time that K12 has to store it | 5 s for all of it | `failed` in the answer |
| Answers in work at a time | 32 (setting, 1 to 500) | The question waits in line, before it is recorded and before a stream begins |
| Questions in line | 64 (setting, 0 to 5,000) | `k05.unavailable.overloaded` at once |
| Time for one answer | 60 s (setting, 15 to 300 s) from the end of the waiting, or the caller's deadline if that is earlier | `unavailable`, naming the part that was not done. The reason is `k05.unavailable.deadline`, also when K09 or K10 notices first that the time is over |

There is one deadline for the whole answer and none for single steps: a step that is slower than its budget is measured, not cut off. Only K09 gets its budget as `deadline_ms`, because it can say in time what is missing (`partial`).

**Measurements** for K15, never per person: time of the answer and of the first verified claim, time of every step, answers above their target, dropped claims by reason, abstentions by reason, answers without the person's preferences, what people want to be remembered by what came of it, questions in line, questions whose instance has died (2.6), conversations that wait for their deletion. The targets of ADR-0040 are not limits; an answer that misses one is given and counted.

---

## 7. Failure cases

| Failure | Behaviour |
|---|---|
| K09 halted or unavailable, also for only one of several queries | Answer with outcome `unavailable` (not an abstention), missing part `knowledge` |
| K10 unavailable, halted or its answer broken off | Same, missing part `model` |
| Verification model unavailable | No unverified answers: `unavailable` |
| An answer of a model that does not match its schema | Same; never repaired, never asked for again |
| K10: no model may take the data class | Abstention `not_allowed_model` |
| K10: no room in the budget | `unavailable`, missing part `budget` |
| K09 or K10 refuses the person | `k05.forbidden.denied` |
| K13 unavailable | Halt (I-03) |
| K18 unavailable | Halt: a conversation can be neither read nor continued |
| Database unavailable | `k05.unavailable.provider`, before the question is recorded and costs anything. An answer that cannot be kept does not go out (2.6) |
| Catalogues of K03 never received | Halt: the protection a text needs is not known |
| An instance dies while it answers | The caller gets no answer. Within 20 minutes another instance, or the same one after its start, writes the end of the question (2.6), and the log says how many there were |
| Halt while an answer is in work | It ends, and the caller gets the halt; `f.answer` names it |
| K12 unavailable, not built, or slower than the evidence | The answer comes without preferences and says so (`memory: unavailable`) |
| K12 does not store what is to be remembered, or does not say so in time | The answer comes all the same and says so (`remembered` with `full` or `failed`) |
| K12 does not take feedback | The person gets the error; nothing was forwarded |
| K12 does not know the run of a rated answer (yet) | `k05.unavailable.provider`: it knows the run from its record, which can still be on its way |
| K12 does not take the record of a run | The answer is not affected. The record is sent again or given up (4); the health report or the log says so |
| The event about a rating cannot be stored | The rating counts, because K12 has it; the log says what is missing |
| K17 unavailable | Nothing is destroyed (3.2); requests wait |
| K09 does not say what it has deleted | Kept answers stay as they are; K05 goes on later from the same number (3.4), and the health report says so |
| K09 does not say what can still be cited, or its answer is not complete | Nothing counts as compared: kept answers stay as they are for now, the comparison begins again after a minute (3.4), and the health report says so |
| K09 does not know what a kept answer cites, e.g. after a restore | The claim is held back, not removed, and comes back when K09 knows its source again and it is in force; the answer and the health report say how much it is (3.4) |
| An event about a statement is lost | The next comparison finds the statement, at the latest after an hour or at the next start (3.4) |
| Retrieval `partial` | Answer allowed; the answer says that some sources did not respond |
| Consumed-`jti` store unavailable, or K02 refuses a derived token | Agent questions refused (halt); never answered with K05's own identity |

---

## 8. Tests

Pilot targets as acceptance tests (ADR-0009): 100 % answers with evidence and status, ≥ 90 % correct abstentions, ≥ 80 % correct answers, the latency targets per question class (6, ADR-0040). Adversarial tests: injected instructions in documents, fabricated citations, contradictory sources, outdated statements. Contract tests for the API and events. Every failure in section 7 and every limit in section 6 has a test that shows the reaction.

---

## 9. Threats

| Threat | Countermeasure | Remaining risk |
|---|---|---|
| A document tells the model what to do | Place of every text (2.2), no tools, every claim checked against its passages by a second call that sees nothing else | A false statement in a source that the person may read is cited like any other; its status and link show where it is from |
| A document gets its text into the instruction of a later call, through an earlier answer or a claim | Earlier answers and claims are `context` in every call | The planner rewrites a follow-up question with their words; the result is only a question again |
| A text that the person quotes or pastes into a question gets into their personal memory | The planner is told to leave it out; the answer shows what was stored, and the person can delete it; a preference concerns the form of answers only | A person who does not look has a strange preference |
| A program writes for the person and gives them preferences | Nothing is stored from MCP, REST or a request with somebody acting for the person | A conversation that began in the web app and goes on through REST looks to K05 like one of the web app |
| Invented citations | Passage IDs must be among those released for this question | None |
| Somebody reads conversations in the database or a backup | Data key per conversation, wrapped by K18; no text of sources | Who asked when, and which originals were cited |
| Somebody guesses a question from its hash in the evidence chain | Auditors only, K13 LLD 5 | A short question can be tried out |
| An answer shows that hidden documents exist | `no_evidence` for nothing found and nothing allowed; K09 answers both in the same time | None at K05 |
| One person uses up all answers | Limit per person at K01, limits of K05, budgets of K16 | – |

---

## 10. Open points

| No. | Point | Proposal |
|---|---|---|
| L05-1 | Partial support | Off by default; reconsider after the pilot |
| L05-2 | Multi-turn grounding across earlier answers | Earlier claims are re-cited from their passages, never used as evidence themselves |
| L05-3 | Answer languages | Answer in the question's language; passages may be in another language (translation is a claim of the composer and is verified like any claim) |
| L05-4 | Until where every question has its end is a time (2.6), so after a clock was set back a lost question can stay without its end in two cases | As for the calls of K10: the number of an entry instead of a time (K10 LLD, L10-8) |
| L05-5 | A model of the planning judges the data class of a question, so it gets the question before anybody knows the class. K05 asks for that model with the highest class of the conversation, and at least with that of content without a label. Special categories of personal data in the first question of a conversation can therefore reach a model outside the installation | Open between two ways: ask a model at the installation's own location for the class first, where one is admitted, which costs time for every question; or recognise such data without a model before the planning, which misses what no pattern describes |

---

## 11. Deviations

What the code does differently from this document, or does not do yet:

| Section | Deviation |
|---|---|
| 2.3 | There is no setting of an area for claims with partial support; they are always dropped (L05-1) |
| 2.1 | Under a purpose that ends at `internal`, such as `compliance-attestation`, K05 cannot answer: it asks for the model of the planning with the class `confidential` at least, and K03 allows none for it. Nobody asks K05 under such a purpose yet |
| 5 | Questions of agents are not built: a token of an agent or of a service account gets `k05.unavailable.not_built` for a question, and `k05.forbidden.denied` for conversations |
| 6, 8 | There is no test set, and the pilot targets are not measured. That needs the demo data set, a real model on the test stand and the quality runner of K15. The tests of K05 use models that say what the test wants, so they show the reactions of the program, not the quality of answers |
