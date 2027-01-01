# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Conversations: begin, list, read and delete. Questions and answers are kept sealed with a data key for each conversation.
- Questions of people, in a conversation or as the beginning of one: a plan by a small model of K10, evidence from K09, and an answer whose every claim is checked against its passages, as one document or as a stream of claims. Without enough evidence there is an abstention with its reason, and without a part that works an answer that says which one is missing.
- Entries for every question and its end, also when the instance that had the question has died, an event for every answer, measurements for the targets of ADR-0040, and limits for the length of a question, the questions of a conversation, the answers at a time and the time of one answer.
- `GET /v1/health` tells K15 whether the instance that answers is ready, degraded or halted. Without its database the unit refuses a question before it costs anything.
- Preferences: an answer follows what its person has told K12 about the form of answers, and says when nobody knows it.
- Remembering: a person can say in a question what is to be remembered; K12 gets their own words, and the answer says what came of it. A message that asks nothing gets the abstention `no_question`.
- Runs: K12 gets to know how each run has ended and which passages were read in it, by reference.
- Feedback: people rate and correct their answers; it counts when K12 has taken it.
- Requests about personal data: K17 gets all conversations of a person for an access request, and an erasure deletes them with an entry in the evidence chain. Legal holds and halts keep them until they end.
- Deleted originals: kept answers lose the claims that rest on an original that K09 has deleted, or on a statement that became invalid with it, and say how many there were. A lost event of K09 changes nothing about that.
- Ended statements: kept answers also lose the claims that rest on a statement that was rejected or replaced. The unit compares everything that kept answers cite with K09 at every start and every hour, so it also finds what no event has told it.
- Held-back claims: what rests on something that K09 does not know, for example after a restore, stays stored but is not given out, and comes back when K09 knows it again. The answer and the health report say how much is held back; an access request gets all of it. Update K13, K09 and K01 before this unit (README, Operations).
- Contradictions: an answer also says how many of the sources that contradict were removed or are held back.
- The end of conversations: at the wish of the person or after 30 days without a question, never against a legal hold, never without evidence, and again after a restore.
- The readiness report has the notice `lost questions` when questions whose instance has died cannot get their end.

### Fixed

- Claims in a draft that says itself that the passages do not answer the question count as dropped. Nobody got them before either, but no number told of them.
- One question whose end cannot be written no longer keeps the questions after it without theirs, and a clock that was ahead or is set back leaves none out as long as an instance runs.
- After a restore, conversations that had ended before a loss in the evidence chain end again. The unit read only the epoch after the loss.
- When the comparison with the evidence chain breaks off after a restore, or another instance starts meanwhile, no conversation is left out any more that had ended more than a day before.
- The evidence chain names a component that was too slow while the answer had time left, such as `k03.unavailable.deadline`, and no longer the time of the answer.
