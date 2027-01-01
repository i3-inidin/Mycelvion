# K17 Co-determination and data protection: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k17-privacy.openapi.yaml`](../../../contracts/k17-privacy.openapi.yaml) with [`k17-privacy.holds.yaml`](../../../contracts/k17-privacy.holds.yaml) and [`k17-privacy.schemas.yaml`](../../../contracts/k17-privacy.schemas.yaml), [`k17-events.asyncapi.yaml`](../../../contracts/k17-events.asyncapi.yaml), [`k17-holders.yaml`](../../../contracts/k17-holders.yaml), [`k17-errors.yaml`](../../../contracts/k17-errors.yaml); evidence types `k17.*` in [`k13-event-types.operations.yaml`](../../../contracts/k13-event-types.operations.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Request service | Data requests, their states and deadlines, legal holds, proof packages | Go, PostgreSQL |
| Holder registry | Which components hold personal data of which kind, and how they erase | Contract `k17.holders.v1`, versioned, part of the image |
| Holder side | What every holder does the same way: follow requests, ask for legal holds, confirm (3.2) | Go library [`libs/go-privacy`](../../../libs/go-privacy/README.md) |
| Fact sheet generator | AI fact sheet and records of processing from configuration | Go; Markdown and PDF output |
| Review views | Read-only views for the review role | Served through K01 |

---

## 2. Holder registry

The registry is the contract [`k17.holders.v1`](../../../contracts/k17-holders.yaml). K17 asks every holder in it in every request, and a request is never complete without the confirmation of each. Who is asked is fixed when a request is opened. A component that begins to keep personal data adds itself to the registry, and its row here, in the same pull request; the library of the holders does not start in a component that is missing there.

| Component | Personal data | Access (Art. 15) | Erasure (Art. 17) |
|---|---|---|---|
| K02 | Directory entry, names, sessions, agents, delegations, standing orders, order key | Export of the person's directory entry, sessions, delegations, standing orders, agents | Names with their key, subject, groups and sessions deleted, standing orders ended; pseudonym kept as tombstone (K02 LLD 3.7). Ring `k02.order/<pseudonym>` (3.4) |
| K01 | Sessions, messages to the person | Active sessions, and the messages that are still there (K01 LLD 5.2) | Sessions ended; pseudonym removed from the messages, so that only numbers stay |
| K05 | Conversations | Export of conversations | Conversation keys destroyed |
| K09 | Objects whose content is about the person, as identified by the request (e.g. the person's own mailbox items, documents they own); statements that they have written, answer for or have reviewed | List of their own items without the content, and these statements (K09 LLD 3.7) | Objects erased (K09 LLD 3.4), derivatives invalidated; other statements stay under the pseudonym |
| K12 | Personal store, run records, feedback | Run records with the person's feedback. Of the personal store only the number of entries: nobody but the person can open them (I-13), and K01 shows them to the person | Personal store deleted; run records stay as numbers without person, run, agent and references. Ring `k12.user/<pseudonym>` (3.4) |
| K13 | Personal parts of entries | Audit package with personal parts for this person (approval needed) | Index of the person removed. Rings `k13.person/<pseudonym>/<year>/<class>` (3.4) |
| K16 | Usage records, reservations, counters | Own usage | Rows deleted at once; sums without a person stay |

Three components have data of people and are not asked. The registry names them under `not_asked`, each with the reason:

- **K18** holds keys only. K17 has it destroy the rings of the person after all holders have confirmed; its destruction certificates are the proof (3.4).
- **K17** itself keeps the requests of a person with their notes, and the legal holds that name them. A person sees their requests in K01. The note is deleted when a request ends. The request with its confirmations and its proof package is the controller's proof that it has answered, and a legal hold that is over the proof of why data was kept: both are deleted three years after their end (setting `KEEP_DAYS`, L17-8), but nothing about a person whom a hold in force names.
- **K19** keeps every action token in its ledger until a day after its end, with the pseudonym of the person for whom the action was authorised, hashes, and names of tools and targets (K19 LLD 7). The rows go by themselves, long before a request is due; without them a step could get a second token.

A component in neither list keeps no data of people. For some of them that is not true yet (L17-10).

From stage 2 (each new LLD adds its row here in the same pull request):

| Component | Personal data | Access (Art. 15) | Erasure (Art. 17) |
|---|---|---|---|
| K01 | Inbound request inbox and log of the person's agents; requests the person sent | Export of own inbox, log and sent requests | Rows deleted; requests sent to others stay with the receiver as the receiver's record |
| K04 | Directory listing of the person's instance (handle, display name) | Own listing | Listing removed with the instance |
| K06 | Session records (input, plan, answer hash, delivered results) | Export of own sessions | Session payloads deleted; hashes in K13 stay |
| K07 | Run state and step outputs of runs the person started or took a task in | Export of own runs and tasks | Outputs of own runs deleted; tasks in others' runs pseudonymised |
| K11 | Declarations with content (e.g. mail text) where the person is principal or recipient | Export of own declarations | Content deleted after the evidence period; parameter hashes stay |
| K21 | Reports of the person about agents and tools, notes of the person on incidents, incidents and obligations that the person answers for (K21 LLD 2.5) | These records, without anybody else who is named there | The words and the pseudonym of the person are removed; the incident stays for the agent's record |
| K01 front (stage 3, ADR-0027) | Conversations, transcripts and voice recordings of external parties; bound customer reference | On request by reference after E1 verification | Deleted at retention end (default 90 days, call audio 30 days) or on request; partners' registrations kept for the contract term. Call transcripts and audio exist only with the caller's consent and `front.call-recording` on (ADR-0029); caller numbers only as keyed hashes, except in a callback task. Credential bindings (reference, public key, name, dates; ADR-0031) in the platform store are listed and erased by reference after E1; bindings in the CRM store belong to the operator's CRM |

Third-party documents that merely mention a person are not erased automatically; K09 lists them for the controller's decision (3.3).

---

## 3. Request flow

1. **Opening.** A person opens a request about themselves in K01. The data protection officer opens one for somebody else of their area, e.g. for a person who cannot sign in any more: K03 action `privacy.manage` on the `PrivacyScope` of the area, in the default policy set the group `privacy-officers`. K02 must know the person and must not have erased them, except after a restore (3.6). An agent can neither open nor see nor decide a request. A person has at most one open request of each kind. An erasure does not wait for an access request: what a holder has erased, it can no longer hand over, and K01 says so before.
2. K17 writes `k17.request` to K13, keeps the request and publishes `k17.request.opened` with the person's pseudonym, the kind, the holders and the due date. In an erasure K02 comes first (3.3).
3. Each holder acts and calls `POST /v1/requests/{id}/confirmations` with its result (3.2). Nobody is signed in then, so holders call on their own account with purpose `system.data-requests`.
4. When all holders have confirmed, K17 has the keys of the person destroyed (erasure) and assembles the **proof package** (3.4). For access requests, the data is delivered to the person in K01 for seven days: K17 gets each page from its holder in the moment in which it is asked for and keeps nothing of it, so there is no copy that would need a key of its own. Whoever opened the request for somebody else gets the data in their place, because that person cannot sign in; another data protection officer does not get it. The entry `k17.access-request` with the name of the holder is in the evidence chain before anybody gets a page.
5. Deadline: one month (GDPR Art. 12(3)); K17 alerts after 14 days if holders are missing (3.3).

A request belongs to the area in which it is opened, and the data protection officer of that area handles it. What is handed over or erased is not limited to the area: a person has one pseudonym and one set of keys in all areas (K02 LLD 3).

### 3.1 Legal hold

A legal hold keeps a person's data that the controller needs for the establishment, exercise or defence of legal claims (GDPR Art. 17(3)(e)), e.g. during litigation or an authority's investigation.

1. A person with the K03 action `legal-hold.manage` on the `PrivacyScope` of the area (default group `legal-hold-officers`, typically legal counsel) proposes a hold: case reference, persons of the area, holders, review date (`POST /v1/legal-holds`). A **second** person with the same right confirms; never the proposer. Release works the same way with two people. Whoever has the right can reject a proposal, also their own; a rejected release leaves the hold in force. K02 must know the persons and must not have erased them, except after a restore (3.6). Those who have left the organisation belong to no area any more and can be named in each (L17-9). Each change is evidenced (`k17.legal-hold`) with the number of persons; the case reference, the persons and the justifications stay in K17. The data protection officers see the register of the holds (`legal-hold.read`).
2. A hold in force keeps the data of the holders it names; the ring of a person counts as data of the component in its purpose, e.g. `k12.user` of K12. K18 refuses destructions of held rings (`k02.order/<p>`, `k12.user/<p>`, `k13.person/<p>/<year>/<class>`) for reasons `data_subject_erasure` and `retention_end`; K13 skips retention destruction of held person rings; holders named in the hold do not delete under retention rules. Every holder asks `GET /v1/legal-holds?pseudonym=` before it deletes; the answer is good for that one deletion, and without an answer it keeps the data. Objects of others that the controller wants to have erased are checked by K17 itself, before it decides (3.3).
3. An erasure request for a held person is answered within the deadline: data outside the hold is erased; for held data the person is told that it is kept under Art. 17(3)(e), without the case details. As soon as no hold in force names a holder and the person any more, K17 publishes `k17.request.resumed` for that holder: it goes on, the erasure completes and the proof package follows. If K18 or a holder still sees a hold that K17 does not know, K17 asks once an hour and not more often.
4. Holds have a review date (default 6 months). When it passes, K17 publishes `k17.legal-hold.review-due` and says so in its health report; K21 keeps an obligation to review it, for operations of the area (K21 LLD 2.3). The hold stays in force until two people release it. Who still needs it proposes the release and has it rejected with the reason: that is the review, and the next one is six months later. K17 publishes `k17.legal-hold.reviewed` with the outcome then, and also when two people have released the hold.
5. Deletions in source systems (e.g. mail in Microsoft 365) are the source's matter; a hold in Mycelvion does not stop them, and the guide tells the customer to set the source's own hold.

### 3.2 What a holder does

Every holder does the same, so units in Go use the library [`libs/go-privacy`](../../../libs/go-privacy/README.md); the holder itself only says what it has, hands over and erases. The library brings the cases that every holder has to pass in its tests.

1. It follows `mycelvion.k17.requests` and keeps every request that names it in its own database, in the same step in which it accepts the event.
2. **Access:** it answers `done` with the address of the export, or `nothing_held`. An export is an operation of the holder's own contract under `GET /v1/data-requests/{request}/…`, only for K17 and with purpose `system.data-requests`: it knows the request from the event, gives at most 1,000 records at a time, the oldest first, and names the following page as `next`, which the caller sends as `after`. The holder registry names the operation; K17 calls no address that a confirmation names. A holder whose entry names no operation yet cannot confirm that it has data: K17 refuses that, because the person would never get it. K17 has the contract of every operation that the registry names; without it, it does not start.
3. **Erasure:** it asks K17 for legal holds. If one keeps its data, nothing is erased and the result is `refused_legal_hold`; it asks again after `k17.request.resumed`. Otherwise it erases and confirms `done` with its evidence, or `nothing_held`. K17 can ask a second time (3.3): then it erases what has come since and confirms again. Objects of others that mention the person are named in a `partial` confirmation for the controller (3.3).
4. **Rectification and objection:** what a holder cannot decide itself, it confirms as `partial` with a note in fixed words, e.g. that names come from the customer's IDM.
5. Before it deletes data of a person at the end of retention, it asks for legal holds in the same way.

Events can come twice and a confirmation can be repeated: acting twice changes nothing, and K17 records the same confirmation once. If K17 cannot be reached, the request waits in the holder and is tried again, nothing is deleted, and the health report of the holder says so.

The event transport keeps an event for seven days (ADR-0036). A holder that does not run for longer would never learn of a request, so K17 publishes its last event again every six days for the holders that have not confirmed yet: `k17.request.opened`, or `k17.request.resumed` for those that it has asked a second time. Each asking has a number (`round`), which the holder names in its confirmation. In a round that it has confirmed already it only sends its confirmation again; in a new one, after `k17.request.resumed`, it acts again. A result of an earlier round does not count, so a confirmation that was late never stands for an erasure that has still to come.

A holder keeps a request until 30 days after `k17.request.completed`, because K17 fetches the export then, at the longest until a year after the due date. After `k17.request.rejected` it drops it at once. It also asks K17 before every step whether the request still counts, for two reasons: that event can have been lost with a restore (3.6), and an older event of the request can come again after it. The holder has dropped the request then and would take it for a new one. A refusal that arrives while a step is already running does not stop that step: what it erases is gone, and the holder takes no further one.

### 3.3 States, deadline and decisions of the controller

| State | Meaning |
|---|---|
| `open` | Recorded; the event is not out yet |
| `waiting_for_holders` | At least one holder has not confirmed |
| `waiting_for_decision` | All have confirmed, at least one left a part to the controller (`partial`) |
| `kept_by_legal_hold` | All that is left is kept by a legal hold |
| `closing` | Everything is confirmed; K17 has keys destroyed and makes the proof package (3.4) |
| `complete` | Nothing is left to do; the proof package exists |
| `rejected` | The controller has refused the request |

The state follows from the parts of the holders and is not set by anybody. There is no way to complete a request without a holder: what a holder does not confirm stays visible as `waiting`, also after the due date.

**Order of an erasure.** Somebody who can still sign in goes on leaving something under their pseudonym in every component, also in those that have erased already. So K17 asks K02 first and alone (`first` in the registry): it erases the person in the directory and ends their sessions, delegations and tokens, and from then on nobody acts under the pseudonym. One hour after K02 has confirmed, K17 asks all others; by then every call, task grant and reservation of the person is over. If a legal hold keeps the directory entry, K17 asks the others at once, because what no hold keeps is erased within the deadline. When K02 has erased the person at last, what the others have confirmed does not count any more, and K17 asks them a second time with `k17.request.resumed`. No request is complete with a confirmation from before the erasure in K02.

**Deadline.** The request is due one month after its opening, on the last day of the month if the day does not exist. After 14 days K17 publishes `k17.request.delayed` once if holders are missing or K18 has not destroyed every key, writes it to K13 and marks the request. Its health report names the number of delayed requests and the missing components, and the measurement `k17.data-requests.delayed` counts them by kind and component.

**Decisions** need `privacy.manage` and a justification, which the person concerned can read:

- `settle` closes the `partial` part of a holder. For an erasure the data protection officer names those of the listed objects that are to be erased; K17 has K09 erase them on behalf of that person (`POST /v1/erasures`) and settles the part when K09 has accepted. All others stay. No other holder erases single objects, and nothing is erased that K09 has not listed. The order:
  1. **Whose data goes.** K17 asks K09 whose data the erasure takes (`listAffected`): the owner of each object, and whoever has written, answers for or has reviewed a statement whose text goes with it. If a legal hold that names K09 is in force for one of them, or for the person of the request, whom the objects mention, K17 refuses the whole decision (`k17.conflict.legal_hold`) and names the objects, not the person. The data protection officer can decide without these objects; the part is settled then, so whoever wants to erase them later waits for the end of the hold before they decide. A hold that is confirmed after this look comes too late for this decision, as with every deletion (3.1).
  2. **Proof.** The entry `k17.request` (`settled`) has the number of the objects and the hash of their list: SHA-256 over their IDs as a sorted JSON array without spaces. The IDs are not in the entry; whoever has them can compare.
  3. **Erasure.** K09 gets the reference of this entry and names it in every `w.deletion`. It is the last step before K17 keeps the decision.

  If the erasure fails, K17 keeps no decision. The entry is not in the proof package, and the same decision can be repeated and gets an entry of its own. What has become of the objects depends on how far K09 was:
  - **K09 had not begun:** no `w.deletion` names the entry, and it stands without effect.
  - **K09 has erased, and K17 cannot keep the decision:** the objects are gone and their entries name the first proof. The repeated decision erases nothing more and settles the part.
  - **K09 had proven its `w.deletion`, and then its commit has failed or the deadline of K17 has ended the call:** the objects are still there, and their entries name the proof of a decision that K17 does not have. The data protection officer can keep the objects now or refuse the request, and a legal hold can be confirmed. K09 carries the proven deletions out at its next start all the same, without asking anybody (K09 LLD 3.4). This cannot happen as long as K09 lists no objects, because nothing is erased that K09 has not listed. It has to be closed before K09 lists any (L17-16).
- `reject` ends a request that still waits for a holder, a decision or the end of a legal hold (GDPR Art. 12(4)). What holders have done until then stays done; those that have not acted drop the request (`k17.request.rejected`). When everything is confirmed, there is nothing left to refuse.

Who has decided is in the evidence chain; the request shows the decision and its justification.

### 3.4 Keys and proof package

**Keys.** For an erasure the registry names rings: `k02.order` and `k12.user` per person, `k13.person` per person, year and retention class. For the evidence chain K17 names every class, because an installation can change how long a class lasts, and every year since that chain began. K13 says when it has accepted its first entry (K13 LLD 5.1) and makes rings by the year in which it stores an entry, so there is none of an earlier year. K17 names every year since 2026 when K13 does not know it any more, because a loss has left nothing of the first epoch, or when the time is in a later year, because a clock was wrong; the log says when the time is still to come. When K13 does not answer, K17 opens no erasure and orders nothing. Two cases stay unseen, and in both the erasure leaves out rings of earlier years. (1) The clock of K13 was ahead over the turn of a year when the chain began, and has been put right since (K13 LLD, L13-13). (2) The log, the index and the checkpoints are all lost and nothing is put back. K13 then has nothing to compare with and begins again with the first epoch, like a new installation (K13 LLD 4.1), while K18 still has the rings from before, and an old backup of the log can have what they open. So nobody begins with an empty chain beside a K18 that is kept: a backup of the chain is put back, also an old one, and the loss gets an epoch of its own (K13 LLD 6.1). K17 has K18 destroy the rings after the last holder has confirmed, because an entry about the person that comes later would create a ring again.

- **Order.** Reason `data_subject_erasure`, the time at which K17 has looked for legal holds, and the ID of the request as the process. K18 destroys nothing more for the same process and ring and returns the same certificate (K18 LLD 4.8). So K17 asks again every minute until the certificate says `executed` and names its entry in the evidence chain (`evidence`); that K18 knows of no such ring, neither one that is there nor one that it has destroyed, is an answer too (`nothing_held`). It does not prove that there never was one: a restore of K18 before the erasure can have lost it (9, L17-21). K17 cannot tell the two apart. It asks for every year and class of the evidence chain, of which most never existed, and no holder says whether the person had a ring. So it does not wait, and the request and the proof package say what K18 has said. `executed` alone is not enough: if K18 is put back to a backup from before the destruction, it finds only in the evidence chain that the ring has to go again. As long as the entry is missing, the request shows the certificate as it is and waits for K18. After an hour the health report of K17 says so, and the request is delayed like every other one. If K18 says later that there never was a ring of which it has already given a certificate, the request shows both (`contradicted`, with the certificate), does not end, and the health report says so at once: K18 has lost the ring and its destruction, and another backup can still have the ring (9, L17-20). When somebody else has had the ring destroyed, or a restore of K18 has lost the order, K18 answers with the certificate of the last destruction, and that is the proof. When the ring, or its versions one by one, had been destroyed after a compromise, K18 makes a certificate for the erasure that names all versions.
- **Second order.** If K02 erases the person only after others have confirmed (3.3), something can have created a ring again since its destruction. K17 then orders the destruction once more, with a process ID of its own, and keeps the first certificate too. If nothing has come since, K18 returns the first one again; it is proven once.
- **Legal holds.** K17 orders nothing for the rings of a component whose data a hold keeps; they are ordered when it ends. K18 asks K17 itself before it destroys. If it sees a hold that K17 has not seen, K17 asks again after an hour. Until then the request is `kept_by_legal_hold`.
- **End.** A certificate names the time from which no backup has the key any more (`backup_free_from`); K17 shows both times, and an erasure can be complete when the keys are destroyed in the store and the evidence chain has that. Then K17 writes `k17.erasure` with the certificates to K13, once.

**Proof package.** When nothing else is left to do, K17 makes the package, and with it the request is `complete`. It is a ZIP archive that K17 makes once and keeps with the request:

| File | Content |
|---|---|
| `request.json` | For an erasure what becomes of it when a backup from before is put back (3.6). The request: what every holder has confirmed, with the references and certificates that it has named, and what it has said about data that came back (3.6); how far each key is; what the controller has decided, without the words; the components that are not asked, with the reason (2); all entries of K17 about it |
| `certificates.json` | Destruction certificates of K18, as K18 has sent them; only if there are any |
| `package.jsonl` | K17's entries about the request with their inclusion proofs, and the checkpoint of K13 to which these lead. It has the form of the audit packages of K13 (K13 LLD 5.2), so the verifier of K13 checks it |
| `manifest.json` | Request, installation, time and the SHA-256 of every file above |
| `signature.json` | `SignatureSet` with `k17.proof` (Ed25519 and ML-DSA-65) over a statement with the request, the installation and the hash of the manifest |

- **Checkpoint.** The proofs need a checkpoint over the last entry. K13 signs one every minute (K13 LLD 4.1); until then the request stays `closing`. If there is none after an hour, the health report says so.
- **Check before use.** K17 checks both signatures of the checkpoint, every proof, and that the content of each entry leads to its leaf. If something does not hold, the request does not end.
- **What the package does not prove is named in it.** K13 gives nobody the personal part of an entry, and the leaf covers it too: the opening of a request for somebody else is `withheld` in part. After a restore the tree of K13 begins anew (K13 LLD 6.1): entries of an earlier epoch stand under `without_proof`.
- **End.** The entry about the end has the hash of the manifest (`proof_hash`). So it is no part of the package, and nobody can replace a package later.

The package has nobody's words, no content and no objects of others. It names people only by their pseudonym: the person concerned, and in an entry whoever has acted. Whoever verifies it needs only the public keys of K17, K18 and K13.

### 3.5 Evidence, events and errors

- **Evidence before effect:** the entry of a change is written before the change is kept, and before K17 has another component do something about it. If K13 does not answer, nothing is opened, confirmed, decided, erased or held.
- **Who is named:** the principal of an entry is the person who acts. Somebody for whom the data protection officer opens a request has a personal part in that entry. All later entries name only the request.
- **Events** go out after the entry they carry, at least once, from the unit's own outbox.
- **Free texts** (notes, case references, justifications) are sealed with the purpose `k17.data` in the unit's database.
- **Halts:** K17 asks for no halt itself, because requests and holds carry out a legal duty and call no agent and no tool. During a halt of the whole installation K03 decides nothing and K18 opens no key for K17: officers cannot act then, nobody can write a text, and no key is destroyed. Holders still learn which holds there are and can confirm. What waits goes on after the halt; deadlines go on during it.
- **Not compared:** `k17.halted.comparison` (503) answers what could let somebody erase too much as long as K17 does not know what its database lacks (3.6).

### 3.6 After a restore

A backup can have data of somebody who was erased since. The database of the holder then has it again, and the note that it was erased is gone with the same restore. K17 still knows, so the holder asks it (`GET /v1/erasures`):

1. **When.** The database of every holder that uses the library has the time until which it has every erasure that K17 has named. A unit asks at each start, from one day before that time on, and when it sees while it runs that the time has gone back. It also asks every hour: a database that was put back to less than a minute ago can show the time that the unit knows. What was erased in that minute can be read until then. If K17 does not answer a unit that was compared before, the unit goes on, asks every minute, and leaves the time where it is, so nothing is left out later. Without a time, or with one that has not come yet, it asks for everything that K17 still has. K13 is not built as a holder yet and does not ask.
2. **What it learns.** The erasures that this holder has confirmed itself: request, pseudonym, due date and the round of the confirmation, also while K17 waits for a new round already. The certificate names the holder, and only the unit with the number of the component as its name speaks for it, here, in a confirmation and in the question whether a request still counts. So it learns nothing about other holders, and no pseudonym that it did not get with the event before. What was refused for a legal hold or never confirmed is not in the list: K17 sends its event for that again (3.2, 3.3). **What the controller has refused is not in it either, also if the holder had erased before the refusal:** the person goes on, and what they have made since is theirs.
3. **What it does.** What its database knows as erased stays as it is, because this is noted in the transaction in which the data goes. Everything else goes the way of a request once more (3.2), with the question for legal holds. Requests that wait begin only after the first comparison, because one that came back with the backup can be one that was confirmed. If K17 has asked for a new round before the comparison, that round erases what came back, and the unit waits for it as for every other repetition. What K17 has named, the time, and what is left are written in one transaction. If the database was put back to an earlier time in the meantime, the holder asks again.
4. **Before it answers.** A unit that takes the gate of the library is not ready until the first look at every erasure is over, and refuses every call. This counts for each instance, whichever one has asked K17. If K17 does not answer, nobody knows whether something is missing, so the unit stays closed; it asks again after a second, then after twice the time, at most after 30 seconds.
5. **Who learns of it.** Only when a holder has found something, or a legal hold is in force, it confirms with `repeated`. It has found something when it had more than one step to do, or when its answer is `done` or has a proof. K17 takes that after the end of the request too. It changes no result: the request shows it as `repetition` with time, result and note, the proof package has it if it comes before the end, and the evidence chain has it as `k17.request` with the change `repeated`, once for each result of a repetition. A holder that finds nothing says nothing, so the first start of a version that asks K17 leaves no entry about a restore.
6. **A legal hold** that is in force now keeps whatever has come back. The holder does not look whether there is something, and says `refused_legal_hold`. Without that the person would go on reading that their data is erased. It asks for the hold every hour, because K17 has its confirmation and sends no event, and says at the end what has become of the data.

**A request that is open in the backup** can have been refused since, and the event about that does not come a second time. So a holder asks before every step of every request whether it may still act (`GET /v1/requests/{request}/check`), before it asks for legal holds. K17 says no when the controller has refused the request, and the holder drops it. If K17 does not know the request, e.g. because its own database is older, the holder does nothing, and the request waits and stands in its health report. K17 answers from its own database, without K02, K13 and K18, once it has compared this database with the evidence chain after its start.

**K17's own database** can come back from a backup too. Then it lacks what was decided since, and the worst of it is a refusal: the request is open again there, and an erasure cannot be taken back. So K17 reads its own entries `k17.request` and `k17.legal-hold`, over all epochs (K13 LLD 5.1), at each start and every minute, from one day before the last comparison on:

| What the evidence chain has | What K17 does |
|---|---|
| A refusal, and the request has not ended here | Refuses it again, with the time and the entry of then and without a second entry. `k17.request.rejected` goes out once more. The words of the decision are lost, because the chain has only their hash; the person sees that and not why |
| A legal hold in force that is only a proposal here | It is in force again, with the second person and the time of the entry |
| A legal hold in force that is not there | Nobody knows whom it names. K17 counts it as lacking |
| A legal hold that was only proposed and is not there | K17 counts it apart from the others. It kept nothing, so it stops nothing |
| A request that is not there and was not refused | K17 counts it as lacking, erasures apart from the others. One that ended so long ago that it has gone with its retention (2) does not count |
| The release of a hold that is in force here | Nothing. The data is kept, and two people release the hold again |

- **What waits for the comparison.** Until the first one after a start is over, K17 asks no holder, orders no destruction of keys, erases no object by a decision and deletes nothing at the end of retention, lets nobody open an erasure for somebody else or propose a hold, and it answers neither whether a request still counts, nor which erasures there were, nor which holds keep somebody. Each of these looks in its own transaction whether the database has the time of the last comparison that the unit knows. So a database that was put back to an earlier time while the unit runs stops them as well. The first comparison needs K13. When K13 fails later, K17 goes on and says so in its health report.
- **Another database server** can have taken over without the last seconds, and a backup can be younger than the last comparison. The time of that comparison is there all the same. So each of these also looks where the answer comes from: since when the server runs (`pg_postmaster_start_time`), and the numbers that the database and the table have there. A dump that is put back makes the database or the table anew, with another number. If one of the three is not what it was at the last comparison, everything waits for the next one, at most a minute. This counts for every restart of the server too. An instance that starts after the change begins with its own first comparison, and that finds what the server lacks: the entry of a refusal and of a confirmation is in the chain before the change is kept.
- **What stays open.** Three ways leave all of that as it was, and then up to a minute can be lacking until the next comparison finds it: the tables were emptied and only their data was put back; a virtual machine went back to a snapshot with its memory, so that the server never started again; an old server goes on answering beside the new one. An instance that still uses the old server compares it every minute as well, so it lacks no more than that as long as K13 can be read. Therefore stop K17 before a database is put back, and end the old server before another one takes over.
- **Proven and not kept.** If the database fails after the entry of a refusal, the officer gets an error, and a minute later the comparison refuses the request all the same, because the chain has it. The confirmation of a legal hold goes the same way.
- **As long as a legal hold is lacking,** nobody learns that no hold keeps the data of a person, because that could be untrue. So nothing is erased in the whole installation, neither for a request nor at the end of retention; all other work goes on. People set the hold again (3.1).
- **No loss is silent.** The health report has the number of erasures, legal holds and other requests that are lacking, and when K17 has found the last one. The log has the identifier, the kind and the area of each. An opening that failed after its entry was written counts as well: the chain cannot tell the two apart, and the person got an error then.
- **How it ends.** K17 does not know whom an erasure was about, so people find that out: whoever had asked opens the request again (L17-15). **Somebody whom K02 has erased** is an exception there: K02 comes first in an erasure, so one that K17 has lost can have stopped before the others had erased, and a lost hold can keep what the others have. So if K17 has found such a loss in their area, the data protection officer can open an erasure for them, and the legal hold officers can propose a hold (see below). When everything is there, the administrator names a time (`MYCELVION_K17_LOSSES_HANDLED_UNTIL`, README). At its next start K17 counts everything as dealt with that it **had found** by then. It keeps in mind what that was, because the chain goes on having the entries.
- **Who is named after a loss.** This counts for an erasure, and for a hold as well, except for the second point:
  - **Before the first comparison** everybody who opens an erasure for somebody else or proposes a hold gets `k17.halted.comparison`, before K17 asks K02 about anybody. So the answer does not tell somebody who is erased from somebody whom nobody knows.
  - **An ended erasure of this person** that K17 has itself keeps the officer from opening another one, if K02 had confirmed its part in it: then it is not the one that is lacking. An earlier refusal without that confirmation does not, because the person can have asked again since. A refusal that K17 knows only from the chain always does, because the backup can be older than the confirmation of K02; then nobody can open an erasure for this person until the refused one goes with its retention. If the controller refuses while K02 is erasing, K17 takes no confirmation any more, so this refusal keeps nobody from it.
  - **A mistake.** K02 tells a typing error apart: it keeps the pseudonym of everybody whom it has erased, and does not know a wrong one. Whoever names another erased person by mistake erases nothing that was to stay, unless the controller had refused that erasure and K17 does not know it or its confirmation by K02. When the chain has a refused erasure that the database lacks, the log has its identifier and area, once after each start of K17, as long as the comparison reads the entry.
  - **What the officer learns.** In an area with a loss 201 against `k17.invalid.person` says that a pseudonym belongs to somebody whom K02 has erased, also to somebody of another area, because K17 does not know whom a loss is about. That stays so for good: a loss can have been left out, so this goes on when the losses count as dealt with, and their rows stay. `k17.conflict.open` can show that an erasure is open. It cannot be avoided if the officer is to open the erasure, and each success leaves an entry with the name of the officer. In an area without a loss the answer is the same for both, `k17.invalid.person`.
  - **Two limits of a hold** that is set again: as long as it is only proposed it stops nothing, and one that is set after the losses count as dealt with counts from its confirmation on. What was erased before is gone. So the holds come first (README).
- **After another restore** everything that is missing is found anew, with a new time. So the setting that still stands from before does not speak for it, also when the same backup is put back a second time and the holds that people had set again are lost with it.
- **One person ends the protection of a legal hold here,** and two have set it. So K17 writes an entry `k17.loss` for each loss before it counts as dealt with, and warns in the log at every start, as long as the setting is there, of what kind and how many they are and until when.

**K02** cannot wait for K17, which needs its tokens first (I-23). Its own entries `k02.person` with the change `erased` name the pseudonym as their principal, so K02 finds in the evidence chain whom it has erased (K02 LLD 3.7). K05 and K09 repeat from the evidence chain as well, by conversation and by object (K05 LLD 3.2, K09 LLD 3.4); asking K17 comes on top.

**The pseudonym** stays the same for ever: K02 keeps it as a tombstone, and nobody gets it a second time. After the erasure it leads to nobody, and it is still the only name under which the data in a backup is found.

**What nobody can repeat:**

- **K17's own database is from the same backup.** Its entries in the evidence chain have the request and not the person, unless they opened it themself. So K17 cannot name an erasure that it has lost to the holders, and only counts it (9, L17-15).
- **The evidence chain has lost the entries as well.** Then nothing in the installation knows of the erasure, and nothing of a refusal either: K17 goes on with a request that is open in its backup, and nobody can open an erasure again for somebody whom K02 has erased, because K17 finds no loss. K13 says which entries are lost (`system.restore`, K13 LLD 6.1). Whoever has the proof package of the request can show that it has to be carried out again; `request.json` says so (3.4).
- **Data that came after the backup** is lost and not erased. What a source delivers again, a holder may take in again, e.g. K09 (K09 LLD 12).

---

## 4. Review role and fact sheet

### 4.1 Review role

The members of the IDM group `reviewers`, e.g. a works council, see how their area is set up, and never what somebody does with it. K03 gives them four rights in their area (`default.review.reviewers-read`); the baseline has no exception for them.

| The review role sees | Where | Right in K03 |
|---|---|---|
| Policy sets with all their versions, and how a proposed one would have decided | K03 | `policy.read` |
| Rule documents for actions, with their versions | K11 | `rule.read` |
| Agents, models, connectors and their admissions, with their versions | K04 | `registry.read` |
| Purposes, data classes, providers and models with their location, retention, holders of personal data | K17: fact sheet and records of processing | `privacy.read` |
| Routing rules, budgets and limits, dashboards (aggregated, at least 5 people) | K10, K16, K15 | none yet (8, L17-12) |

The role does not have `audit.read`: K03 knows the area of an entry in the evidence chain, not its type, so the right would open every entry of the area with the pseudonyms in it. The history of a change comes from the versions of the object itself.

- **People-related agents** (ADR-0026): admission waits for the review role's approval (works council, employees' trustee or equivalent) and a completed DPIA from the K17 template; the fact sheet lists the agent, its availability-only purpose and the boundary.
- **Change notification:** configuration changes flagged `co_determination` (K03 LLD 5.2) notify the review role and can require its approval before activation (installation setting).

### 4.2 Fact sheet and records of processing

- **AI fact sheet** (`getFactSheet`): for everybody who uses the installation. It has what is true for every installation (what the system is for, how people keep control over agents, what the assistant cannot do), the purposes, the data classes, the providers of models with their location, the data classes each may receive at most, where data about people is kept and what an erasure does to it, and whom to ask (setting `CONTACT`; without it the sheet says that nobody is named). It serves transparency duties under the EU AI Act for deployers and information duties under GDPR Art. 13/14 as input; the customer adapts the wording.
  - **Sources:** the catalogues of K03, the providers and models of K10 that are not withdrawn, the registry of holders (2). K17 reads them on its own account and copies what they say. Where a source says nothing, e.g. whether a provider trains with the data, the sheet says that it is not stated.
  - **Current:** every ten minutes K17 compares the sheet with its sources. If it reads differently, the change goes to the evidence chain (`k17.configuration`, with the hash of the new sheet) and then to `k17.fact-sheet.changed`. If a source does not answer, the sheet stays as it is, its date of the last comparison stays too, and health says why. The first sheet is made when somebody asks for it, if no round has made it yet; without the sources there is none, and the answer is an error.
  - **Forms:** JSON for K01, which can show the statements in the language of the reader by their ID, and markdown in English.
- **Records of processing** (`getRecords`): one record per purpose from the K03 purpose catalogue, with legal basis, data classes, recipients and retention, from the same comparison as the sheet. Recipients are the providers with a model that may receive at least one of these data classes, with their location; one with the location `local` is part of the installation. For the data protection officer and the review role (`privacy.read`).

---

## 5. Pilot mode

A setting of an area with start, end and the groups that take part (`setPilot`, right `pilot.manage`, by default for the group `feature-admins`). It belongs to an area because the policy set that limits access does too (K03 LLD 5.1), and because nobody decides for another area (I-15).

- **What it does:** it tells people. K01 shows a banner and the way to the fact sheet (K01 LLD 4), and K15 measures the pilot targets daily.
- **What it does not do:** keep anybody out. For that the policy set of the area has a rule that forbids what people outside the pilot groups may not do. K17 does not write this rule and does not check that it is there; the README has an example.
- **States:** `planned` until the start, `running` until the end, then `over`: the pilot does not end by itself, because leaving it is a decision. Health says that a pilot is over until somebody ends it or moves the end.
- **Changes** are configuration changes with evidence (`k17.configuration`, `enabled`, `changed` or `disabled`, with the hash of the setting), written before the change counts. The same setting again changes nothing.

---

## 6. Legal frame

Mycelvion is built by INIDIN OÜ under Estonian and EU law. Relevant: GDPR, the Estonian Personal Data Protection Act, the EU AI Act. National co-determination rules apply on the customer's side (e.g. German works council rights for systems that can monitor employees); K17 supplies the role and the information such agreements need, but does not encode a specific national law.

**Attestation records.** Confirmations of mandatory information and training (K07 LLD 5.1) are processed under purpose `compliance-attestation` (GDPR Art. 6(1)(c), e.g. the deployer's AI literacy duty under EU AI Act Art. 4) and are held by the customer's LMS or HR system, not by Mycelvion; K17's records of processing list that recipient. Campaign counts in K07 are not personal data at group sizes of 5 or more.

---

## 7. Tests

Complete erasure across all holders with proof package verification by the K13 verifier; no request completes without the confirmation of every holder; a holder whose database came back from a backup erases again before it answers; K17 with a database from a backup refuses again before anybody can erase, has its holds in force again, names in number what it lacks, and does not take a setting from before the restore for an answer; legal hold blocks destruction and retention, needs two people for set and release, erasure during a hold answers in time; access export completeness; no pseudonym, name or free text in logs, measurements and evidence; review role cannot reach individual data; fact sheet changes with configuration; deadline alerts.

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L17-1 | Identifying documents "about" a person in K09 | Own items automatically; others listed for decision |
| L17-2 | Approval workflow for personal parts in audit packages | Two people (DPO and one other role), evidenced |
| L17-3 | An erasure begins when the person opens it, and cannot be taken back. Nobody looks first whether the controller must keep something (GDPR Art. 17(3)) except through a legal hold | Setting that holds back erasures until the data protection officer releases them |
| L17-4 | The deadline can be extended by two months (GDPR Art. 12(3)) | Decision `extend` of the data protection officer, of which K17 tells the holders |
| L17-5 | The data protection officer has to know the pseudonym of a person; no contract finds it by name | Search in the directory of K02 with `privacy.manage` |
| L17-6 | As soon as K02 has erased the person, they have a new pseudonym and does not find the old request in K01 | The data protection officer hands over the proof package |
| L17-7 | A person in several areas is erased in all of them, although only one controller was asked | Data protection officers of all areas of the person agree first |
| L17-8 | How long K17 keeps its own requests, proof packages and legal holds that are over | Three years, like the class `standard` of the evidence chain; the operator can change it |
| L17-9 | K02 takes all groups, and with them the areas, from people who leave. So every area can hold their data and open requests for them | K02 keeps the areas that a person had last until it erases them |
| L17-10 | K03 (versions of the policies), K04 (owners of agents, versions, admissions), K08 (who has begun a test run and who has decided an open case, with the reason) and K18 (feature switches) keep who has proposed, approved or changed something, and are not in the registry yet | Under `not_asked`: these pseudonyms belong to an office and prove who has decided; after the erasure in K02 they have no name any more |
| L17-11 | Wording, language and contact of the fact sheet belong to the customer. The statements are in English, and another wording needs another version of K17 | K01 translates the statements by their ID; a text of the customer beside the sheet when one asks for it |
| L17-12 | The review role cannot see routing rules (K10 shows them only with `model.manage`), budgets and limits (K16 shows them only with `cost.read`, which also opens the usage of people) and dashboards (K15 LLD, L15-4) | A right of its own for reading them at K10 and K16, without usage |
| L17-13 | Approval of the review role (4.1): the contract of K04 has no place for it, `k03.policy-set.changed` does not say `co_determination`, and K03 does not wait for an approval before it activates a set | One change of the contracts of K03, K04 and K17 together |
| L17-14 | A legal hold names people of the area only. Nobody can hold the data of an external party (`x-…`, ADR-0027), e.g. in a dispute with a customer whose conversation is in the evidence chain; it ends with its retention | Decide with the front of K01 (stage 3): a hold also takes the reference of an external party |
| L17-15 | After a restore of its own database K17 counts the requests that were opened since the backup, and cannot take them up again, because it does not know whose they are (3.6) | K02 puts the request into its entry `k02.person` (`erased`) and names the erasures since a time to K17 only. K17 reads its own entries `k17.request`, takes every erasure up again whose person K02 or the entry itself names, under the same identifier and in a new round, and says in the evidence chain which requests it could not take up. Until then it names no erasures to a holder |
| L17-16 | K09 lists no objects of others yet (K09 LLD 12), so no decision erases one. Before it lists any: (1) a deletion that K09 has proven and not carried out is carried out later, whatever was decided since (3.3); (2) a decision settles the whole part, also when the list was not complete or a legal hold keeps some of the objects; (3) a decision that K17 refuses because of a legal hold leaves no entry; (4) one object of another area lets K09 refuse the whole decision | (1) K17 proves with a second entry that the decision has failed, as K02 does with `refused`, or K09 asks K17 before it repeats; (2) K09 says whether its list is complete, and held objects stay open as `kept_by_legal_hold`; (3) an entry for the refusal; (4) K09 lists only objects of the area of the request |
| L17-17 | K17 opens requests and legal holds only for people whom K02 knows. The personal store in K12 of somebody whom K02 will never know again therefore stays for good | A kind of request of its own that concerns only K12 and needs a second person (K12 LLD 7, L12-7) |
| L17-18 | A restore of K18 brings destroyed rings back. K18 destroys them again under a new certificate, and only then does the time run from which no backup has them (`backup_free_from`). K17 keeps the first certificate, whose time is too early then: it does not ask again after `executed` | K17 repeats its orders once a day until `backup_free_from` is over. K18 answers with the certificate of the last destruction (K18 LLD 4.8), and K17 keeps the later one beside the first and shows its times. A proof package that is made already stays as it is, and the entry `k17.erasure` gets a second one for the new certificate |
| L17-19 | ~~K18 answers `executed` also when the entry `k18.key.destroyed` has not reached K13 yet. K17 stopped asking then, and after a restore of K18 the keys worked again without anybody noticing (K18 LLD 6.2)~~ | Solved 1 Jan 2027: K17 asks until the certificate has `evidence`, and only then counts a ring as destroyed and writes `k17.erasure` (3.4) |
| L17-20 | K18 has given a certificate that has not reached the evidence chain, and is then put back to a backup from before the ring was made. It knows neither the ring nor the certificate, and the erasure stays open (3.4). Nobody can end it: K17 goes on asking, and only a backup of K18 that still has the ring or the certificate helps. If K18 has answered in between that a legal hold keeps the ring, K17 has dropped the certificate, and the order is `nothing_held` although there was a ring | K18 enters a certificate that K17 shows it into the evidence chain, or the controller decides with a justification that the certificate is enough. Decide with K18 |
| L17-21 | A ring that a restore of K18 has lost before the erasure counts as `nothing_held` (3.4). If K18 still knows an older version of it that was destroyed, it answers with the certificate of that one, although the restore has lost a newer version. If K18 is put back to a later backup afterwards, the ring is there again, the evidence chain has nothing about its end, and nobody asks again. The holders have erased what it sealed, but older backups of them can be opened with it until they expire | With K18, and with it L17-20: when data is to end, the certificate and the entry of K18 hold for all versions of the ring up to a number that stands in both, also for versions that K18 does not know. The number of a version is the time of its creation (K18 LLD 4.7), so the comparison after a restore destroys what comes back. A ring that is made later gets a higher number and stays, and a repeated destruction keeps the number of the first one. `k18.key.destroyed` needs a new version for it. Asking the holders is no way: K12 knows whether there was a store, but not for a store that it has lost itself |

---

## 9. Deviations

Where the code knowingly differs from this design (guideline 4).

| Design | Code | Why |
|---|---|---|
| 2, 3.3: K09 lists documents of others that mention the person | K09 does not look for them. It confirms every erasure as `partial` with a note that says so, and the data protection officer settles that part | K09 has only the pseudonym, and texts have names (K09 LLD 3.7, 12) |
| 3.6: a unit does not answer before it has erased again | The library repeats in every holder that uses it, and the health report says what is missing. No unit takes its gate yet | Each holder follows in a change of its own |
| 3.6: K02 repeats from the evidence chain | Until then only K17 names the erasures to K02, and K02 answers meanwhile | Follows with the change of K02 |
| 3.6, L17-15: K17 takes erasures up again that its own database has lost | Not built. K17 counts them, and names to a holder only what its database has | The contract of K02 comes first |
| 3.6: two people say that losses are dealt with, and the proof names them | A setting of the administrator says it. The proof has the losses and the time, and not who it was | An operation for it needs a place in K01 |
| 4.2, contract: the fact sheet as PDF | `format=pdf` answers `k17.unavailable.not_built`; markdown and JSON are there | Making a PDF needs a library that no ADR allows yet. K01 can print the sheet |
| 4.1: people-related agents wait for the review role and a data protection impact assessment, and stand in the fact sheet | Not built. The sheet has no agents | The contracts have no place for the approval (L17-13), and the template of the assessment is a legal text that nobody has written yet |
| 4.1: changes flagged `co_determination` notify the review role and can wait for its approval | Not built | L17-13 |
