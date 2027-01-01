# k17-privacy

## Purpose

Handles requests of data subjects, keeps legal holds, and gives works councils and data protection their views. Design: [HLD](../../docs/components/K17-codetermination-privacy/hld.md), [LLD](../../docs/components/K17-codetermination-privacy/lld.md).

| Part of the design | State |
|---|---|
| Legal holds with two people, register, answers to holders, reviews (LLD 3.1) | built |
| Requests of people: opening, the order of the holders, confirmations, deadline (LLD 3, 3.3) | built |
| Decisions of the controller (LLD 3.3) | built |
| Handing over the data of an access request (LLD 3) | built |
| Destruction of keys, proof package (LLD 3.4) | built |
| Erasures that a holder has to carry out again after a restore (LLD 3.6); after a restore of the database of K17 itself not yet | built |
| Fact sheet and records of processing (LLD 4.2); as PDF not yet | built |
| Pilot mode of an area (LLD 5) | built |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k17.privacy.v1` | 0.13 | provided |
| `k17.events.v1` | 0.4 | published |
| `k17.holders.v1` | 0.7 | who keeps data of people, through [go-privacy](../../libs/go-privacy/README.md) |
| `k02.identity.v1` | – | called: whether a person can be named in an area |
| `k09.retrieval.v1` | 0.20 | called: says whose data goes with the objects that the controller has chosen, erases them, and hands over what K09 has about a person |
| `k01.internal.v1`, `k02.identity.v1`, `k05.assistant.v1`, `k12.experience.v1`, `k16.budget.v1`, `k21.incidents.v1` | – | called: what these holders have about the person of an access request, by the operations that `k17.holders.v1` names |
| `k10.model.v1` | 0.6 | called: providers and models for the fact sheet |
| `k13.checkpoints.v1` | 0.2 | called: the checkpoint to which the proofs in a proof package lead |
| `k03.decision.v1`, `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md); the catalogues of K03 also for the fact sheet |
| `k15.telemetry.v1` | 0.20 | reported: the measurements `data-requests.delayed` and `data-requests.remaining`, besides what every unit reports |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K03, K13 and K18, a PostgreSQL database and the event transport.

## Test

`go test ./...` in this directory; the tests start PostgreSQL and NATS in containers. The rules of requests and legal holds are tested without anything else (`src/domain`). The tests in `src` run the whole unit: stand-ins answer for the trust kernel, for the directory of K02, for K09, for the exports of the holders, for the catalogue of K10 and for the checkpoints of K13, a consumer follows the events, and a simulated K16 does what a holder does ([privacytest](../../libs/go-privacy/README.md)). The clock of the unit belongs to the test. A proof package is checked as somebody would who has nothing but the package and the public keys. One test checks every operation of the contracts.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of the database ([go-store](../../libs/go-store/README.md)), with the prefix `MYCELVION_K17_`, and:

| Setting | Meaning |
|---|---|
| `FACTS_ADDRESS` | Where K02 answers questions about people, if its directory is a unit of its own; otherwise `K02_ADDRESS` |
| `K09_ADDRESS` | Where K09 erases objects that the controller has chosen, and hands over what it has about a person |
| `K13_CHECKPOINT_ADDRESS` | Where K13 gives its signed checkpoints |
| `K01_ADDRESS`, `K02_ADDRESS`, `K05_ADDRESS`, `K12_ADDRESS`, `K16_ADDRESS`, `K21_ADDRESS` | Where the holders hand over what they have about a person. Every holder with an export in `k17.holders.v1` needs one |
| `K10_ADDRESS` | Where K10 has its providers and models, for the fact sheet |
| `KEEP_DAYS` | How many days requests and legal holds stay after their end, between 30 and 3653; without it 1096, i.e. three years (LLD 2) |
| `LOSSES_HANDLED_UNTIL` | After a restore of the database of K17: people have dealt with everything that K17 had found missing by this time, e.g. `2027-01-04T10:00:00.000Z`. It has to be in the past, and takes effect at the start. Without it nothing counts as dealt with. It ends the protection of legal holds that are still lacking, so K17 writes that into the evidence chain and warns of it at every start as long as the setting is there. Take it away afterwards: what was dealt with stays so. After another restore everything that is missing is found anew and needs a later time. K13 has to know the event type `k17.loss` first, so update K13 before; otherwise it refuses the entry, the comparison fails, and everything goes on waiting for it |
| `CONTACT` | Whom people can ask about the platform, for the fact sheet, at most 500 characters. Without it the sheet says that nobody has been named |

## Fact sheet

Everybody who is signed in can read what the installation is set up to do (`getFactSheet`), as markdown in English or as JSON for K01. K17 makes it from the catalogues of K03, the providers and models of K10 and the registry of holders, and compares it with them every ten minutes. Wording that only the customer knows, e.g. for the information of employees, belongs beside it; the sheet is an input for that and no legal text.

`getRecords` gives the data protection officer and the review role one record per purpose for the records of processing (GDPR Art. 30). What target systems of actions receive is not in them.

## Pilot mode

Somebody with the right `pilot.manage` sets a start, an end and the groups that take part, for their area. K01 shows a banner while the pilot runs. The setting itself keeps nobody out. For that the policy set of the area needs a rule of its own (K03 LLD 5.1), for example in a set named `sales`:

```
@id("sales.pilot-only")
@reason("pilot mode: only the pilot group works with models")
forbid (principal is Mycelvion::Person, action == Mycelvion::Action::"model.use", resource)
unless { principal in Mycelvion::Group::"<object ID of the group in the IDM>" };
```

Without models neither the assistant nor an agent works for anybody else in the area. When the pilot has been ended, two people take the rule out again.

## Proof package

The person concerned and the data protection officer get a ZIP archive about a complete request (LLD 3.4). To verify it:

1. Verify `signature.json` with the public keys that K18 publishes for `k17.proof`. It signs the hash of `manifest.json`.
2. Compare the hashes in `manifest.json` with the files.
3. Check `package.jsonl` with the verifier of K13 and the public keys for `k13.checkpoint`: the entries of K17 stand unchanged in the evidence chain of the installation.
4. Verify the certificates of K18 in `certificates.json`; each has its own signature.

The hash of the manifest is also in the entry `k17.request` with the change `completed`.

## Operations

Health as in every unit. Notices that need somebody although the unit works:

| Notice | Meaning |
|---|---|
| `reviews of legal holds: legal holds to review: <n>` | The review date of so many holds has passed. They stay in force. Two people release a hold, or one of them rejects the release because the hold is still needed |
| `reviews of legal holds: they wait: <reason>` | The last look at the review dates has failed; the next one follows after a minute |
| `requests of people: delayed: <n>, waiting for <components>` | So many requests have waited for more than 14 days for a holder, or for K18 to destroy keys. Look at the health report of the components that are named; the measurement `k17.data-requests.delayed` counts them by kind and component, and K15 makes an alert of it |
| `requests of people: with keys that k18 has destroyed without an entry in k13 for an hour: <n>` | K18 has destroyed keys for so many erasures, and its entries about that do not reach K13. K17 counts none of these keys as destroyed, because a restore of K18 would bring them back. Look at the health report of K18. It sends the entries by itself when K13 takes them |
| `requests of people: with keys of which k18 has given a certificate and says now that there were none: <n>` | K18 came back from a backup from before these keys were made, and the evidence chain does not have their destruction. K17 does not count them as destroyed and goes on asking. `keys` in the request shows them as `contradicted` with the certificate. Find out which backup K18 came back from, and whether another one can still have the keys. The request goes on when K18 knows the key or its certificate again (LLD, L17-20) |
| `requests of people: without a proof package for an hour: <n>` | For so many requests everything is done, but K13 has not signed a checkpoint over their last entry. Look at the health report of the unit of K13 that signs checkpoints |
| `requests of people: they wait: <reason>` | The last look could not do everything; the next one follows after a minute. Without K13 nobody is asked again and no deadline is looked at. Without K18 only the destruction of keys and the proof packages wait |
| `comparisons with the evidence chain: they wait: <reason>` | K13 has not answered. After a start nobody is asked, nothing is erased, and holders get no answer about requests, erasures and legal holds until the first comparison is over. The same counts when the server of the database has started again or another one has taken over. Otherwise only this notice shows it, and everything else goes on |
| `comparisons with the evidence chain: the database lacks what the evidence chain has: <numbers>, the last found at <time>` | The database came back from a backup, and requests or legal holds were opened since. See below. As long as a legal hold is among them, nothing is erased in the whole installation. One that was only proposed is counted apart and stops nothing |
| `comparisons of the fact sheet: they wait: <reason>` | K03, K10 or K13 has not answered. The sheet stays as it is and says when it was last compared; the next comparison follows after a minute |
| `pilots: over, and nobody has ended them: <n>` | The end of so many pilots has passed. Somebody ends the pilot or sets another end; until then K01 is told that it is over |
| `deletions at the end of retention: they wait: <reason>` | Requests and legal holds stay longer than they should, also as long as a legal hold is lacking after a restore. The next look follows after a minute |
| `events of data protection: <reason>` | Events wait because the event transport does not take them. They go out later |

The measurement `k17.data-requests.remaining` says for each kind of request how many seconds are left until the first one is due, below zero after that day. When seven days are left, K15 calls the person on duty, also if only a decision of the data protection officer is missing.

Without K13, K18 or the directory of K02 nobody can set a hold, and without K03 or K18 nobody can read one. Nobody can open or decide a request without K13 and K18, and no confirmation counts without K13. Without K09 a decision that erases objects changes nothing and can be repeated; if only the erasure fails, its entry stays in the evidence chain, and K09 can still erase what it had proven until then (LLD 3.3). Without a holder nobody can fetch what it has about a person; the seven days go on. Holders learn about legal holds as long as the database answers, once it was compared with the evidence chain after the start; without an answer they delete nothing.

**After a restore of a holder** nothing has to be done here: the holder asks for its erasures and carries them out again. The request shows in `repetition` when, and with which result; `refused_legal_hold` there means that a hold keeps what came back. **After a restore of the database of K17 itself** K17 compares it with its own entries in the evidence chain, before anything is erased (LLD 3.6). A request that was refused since is refused again, without the words of the decision, and a legal hold that was confirmed since is in force again. What was opened since is gone. The health report says how many erasures, legal holds and other requests that are, and the log has the identifier, the kind and the area of each:

1. **Legal holds first,** because nothing is erased until then. The people with `legal-hold.manage` in the area know the case; they propose and confirm the hold again.
2. **Erasures and other requests.** K17 does not know whose they were. The data protection officer of the area asks who had opened one and lets it be opened again. If K02 has erased the person already, the officer opens the erasure with their pseudonym; so do the people of step 1 with a hold. K17 allows that only after such a loss in the area. It answers `k17.invalid.person` if it has an ended erasure of this person in which K02 had erased them, or a refused one that it knows only from the evidence chain, because then the backup can lack what K02 had confirmed. **Name nobody whose erasure the controller had refused:** if K17 has lost that one too, nothing keeps the erasure from being carried out. The log has the identifier and the area of each such refusal (`the evidence chain has a refused erasure that the database lacks`), without the person, so ask the data protection officer of the area. A proof package that somebody has kept shows which erasure it was; a complete one has to be carried out again as well, because the holders may have the data again.
3. When everything is there, set `MYCELVION_K17_LOSSES_HANDLED_UNTIL` to the time in the notice and start K17 again. Everything that was found by then counts as dealt with. **Do not set it before the legal holds are in force:** a hold that is only proposed stops nothing, one that is confirmed later counts from then on, and from the start with the setting on holders learn that nothing keeps the data of a person whom only a lost hold named.

**The first start of a version that compares** reads everything that K17 has ever written. So it can count requests as lacking although nobody has put a backup back: their entry was written and then the opening failed, and the person got an error. Deal with them in the same way.

If a later backup turns up, K17 begins with that one, and what it has is not lacking any more.

A request shows `open` until the event transport has its first event, and every holder that has not confirmed stays `waiting`, also after the due date. An erasure is `closing` as long as K18 has not destroyed every key of the person and proven that in the evidence chain; `keys` in the request says how far it is. Every request is `closing` until its proof package is there, usually for a minute.

One log line per request, without content.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person behind it where the contract says so. K03 decides about the person (`legal-hold.read`, `legal-hold.manage`, `privacy.manage`, `privacy.read`, `pilot.manage`), always for the area of the token. A hold of another area is answered like one that does not exist, and so is every request that the caller may not see.
- Everybody can open and see their own requests without a right. So the unit itself refuses agents and every other purpose than `audit` there.
- A holder confirms only its own part: the certificate names it. Only the unit whose name is the number of the component speaks for it. Another one, such as a connector of K09, can confirm nothing, and learns neither the state of a request nor who had an erasure (`k17.forbidden.holder`). It can ask for legal holds, because each unit that deletes has to. It confirms a round, so a late confirmation from before the erasure in K02 counts for nothing.
- After a restore a holder learns the pseudonyms of the erasures that it has confirmed itself, and nothing about others. A request that the controller has refused is never among them, because the person goes on and nothing of theirs may be erased. Whether a request still counts, a holder learns only for those that K17 has sent it. Both questions need the certificate of a holder and the purpose `system.data-requests`.
- Nobody can complete a request without a holder. K17 signs a proof package only after it has checked the checkpoint and the proof of every entry itself.
- The data of an access request is only for the person concerned and for the data protection officer who has opened the request for them. K17 gets each page from its holder in that moment, writes the entry `k17.access-request` before anybody gets it, and keeps and logs nothing of it.
- A decision about a request needs `privacy.manage` in its area. K09 erases objects in the name of the person who decides, and only those that it has listed itself. The entry about the decision comes first, and K09 names it in each deletion.
- Objects that belong to somebody under a legal hold are not erased, not even for the request of somebody else. The refusal names the objects, so whoever decides learns that a hold keeps them, but not whose it is.
- Nobody confirms their own proposal, neither of a hold nor of its release. An attempt is in the evidence chain.
- A change takes effect only after K13 has taken its entry. The entry has the holders, the number of people and the hash of the justification, never the case or a person.
- Case references, justifications and the notes of people are sealed with `k17.data` before they reach the database. Pseudonyms are in the clear there, because holders ask with them.
- A holder learns the ID of a hold, its holders and since when, and only with the purpose `system.data-requests`.
- An answer to a repeated request is read from the database again and shows the state of now; only the ID of the hold or the request is remembered.
- No log line and no measurement names a person.
