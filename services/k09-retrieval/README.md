# k09-retrieval

## Purpose

Finds passages, originals and availability; every hit has its own decision. Design: [HLD](../../docs/components/K09-knowledge-layer/hld.md), [LLD](../../docs/components/K09-knowledge-layer/lld.md).

Built so far are questions by words and by meaning with passages as evidence, passages and originals for citations (LLD 4), the administration of sources and knowledge spaces (LLD 2.3 and 2.4), the state of the indexes of an area with the work that was given up for them (LLD 3.1), the deletion log with the erasures that K17 decides about (LLD 3.4), statements that people write, review and list and that questions find like passages (LLD 2.2 and 4.2), and requests of people about their data (LLD 3.7). Not built yet: live search and live checks in the sources, questions of agents (LLD 12). Every other operation answers `k09.unavailable.not_built`.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k09.retrieval.v1` | 0.21 | provided: `retrieve`, `getPassage`, `getOriginal`, `createStatement`, `reviewStatement`, `listStatements`, `listSources`, `configureSource`, `changeSource`, `listSpaces`, `configureSpace`, `getIndexes`, `repeatWork`, `listDeletions`, `checkReferences`, `listAffected`, `erase`, `exportRecords` |
| `k09.availability.v1` | 0.2 | provided |
| `k09.events.v1` | 0.3 | published: `k09.source.state`, `k09.statement.changed`; for erased objects `k09.original.deleted` and `k09.derivative.invalidated` |
| `k03.decision.v1` | 0.6 | called for the rights `read`, `write` and `knowledge.manage` and for the catalogues, with [go-trust](../../libs/go-trust/README.md) |
| `k10.model.v1` | 0.6 | called for the vector of a question (`embed`), on behalf of its person |
| `k18.key-service.v1` | 0.6 | called to open originals and the titles of earlier revisions, and to seal and open the texts of statements |
| `k17.privacy.v1`, `k17.events.v1`, `k17.holders.v1` | 0.12, 0.4, 0.7 | requests of people and legal holds, through [go-privacy](../../libs/go-privacy/README.md) |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K10, K13, K14, K17, K18, the PostgreSQL database that it shares with `k09-ingest`, the event transport, and three programs that are not ours: the indexes [k09-search](../k09-search/README.md) and [k09-vectors](../k09-vectors/README.md) and the store [k09-originals](../k09-originals/README.md).

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, NATS, the indexes and the store in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md), and a stand-in for K10 makes vectors of the words of a text.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)), and of the database, the store and the indexes ([go-knowledge](../../libs/go-knowledge/README.md)), `MYCELVION_K09_K10_ADDRESS`, the address of the model gateway, and `MYCELVION_K09_K17_ADDRESS`, the address of K17. Database, store and indexes are the same as those of `k09-ingest`.

Sources and knowledge spaces are not settings. A person with the right `knowledge.manage` sets them up through K01.

## Operations

Health as in every unit. One log line per request, without content. The unit is not ready without the database and without the catalogues of K03. The notice `events of changes` in the health report says since when events wait because the event transport does not take them; the change itself is in effect.

- Health reason `deletions`: the unit compares its deletions with the evidence chain at every start, and answers `k09.halted.deletions` until none is missing. If it does not end, look at the log line `deletions are not compared`, which has the reason in `code` and `error`. If `error` names K13, it does not answer, or takes nothing from K09 yet because it has begun a new epoch and two people have not released the halt. With `k09.halted.deletions` numbers are missing that the evidence chain has lost as well. Waiting does not help then, and neither does the other unit: restore a later backup of the database, or begin with an empty one and let the connectors deliver everything again (K09 LLD 8). If `error` says `this unit may not write the type`, somebody else has written a deletion: nothing is deleted, and the way on is in the [README of `k13-acceptor`](../k13-acceptor/README.md#operations).
- Health notice `data requests`: requests of people cannot be carried out or confirmed; it has the last reason. They go on by themselves once it is gone.
- Health notice `k09-search`: the full-text index does not answer. Questions are then answered by meaning only (`mode: vector`, `completeness: partial`), or with `completeness: unavailable` when there are no vectors either. Single passages are refused as `k09.unavailable.provider`.
- Health notice `k09-vectors`: the index of the vectors does not answer. Questions are then answered by words only (`mode: fulltext`), and the answer is complete.
- Log line `full-text index does not answer` or `nothing is looked for by its meaning`: a part of a search is missing; `code` names the reason. With `forbidden.denied` or `forbidden.no_model` no model may be used for questions: look at the rules of K10 for the area.
- Health notice `k09-originals`: the store does not answer. Originals are refused as `k09.unavailable.provider`; questions go on.
- Log line `statement rests on more than its space may have`: a source of the statement with this `id` has got a higher data class than the space takes, or a label that nobody can translate. Nobody gets the statement until an administrator raises the class of the space or somebody writes a new one.
- Log line `the index has another text than the metadata` (error): the passage with this `id` is not given out. Either the index was changed by somebody else, or K09 has a defect.
- An answer without evidence takes until the next full half second. That is intended (see below) and no sign of load.

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- K03 decides about every item at the moment of the question, with the readers that the metadata have, and nothing is given out without its entry in the evidence chain (I-03, I-04). What the index returns is only a hint.
- An answer never tells that something was left out: no counts, no policy version without evidence, and the same time for nothing found and nothing allowed.
- The token limits a person as well: its scope names all knowledge of the area or single knowledge spaces, for reading and for writing on their own.
- Nobody can write a statement about something they may not read, and no answer tells why something counts as not found. Whoever may write in a space needs the right to read a statement all the same.
- A statement is evidence only in the state it has just before the answer leaves. What was rejected, replaced or erased since the search is not given out, and relations to statements that the person may not read are left out.
- Statements and the justifications of their reviews are sealed under `k09.data`. An erasure of one of their sources takes them away, also from the answers that are kept for repeated requests, which never have the text.
- Originals are given out only under the purposes `answer-question`, `act-on-behalf` and `audit`.
- Words of a question are in the evidence only as a hash, and never in the log. K10 gets them to make a vector of them, on behalf of the person and as content without a label.
- K03 decides about every operation of the administration. A list has only what the person may set up; a source of another area is answered like one that does not exist.
- What belongs to a person goes only to K17, and only for a request for access that K17 has sent. An erasure asks K17 for legal holds first. Every confirmation says that K09 has not looked for the person in objects of others.
- Otherwise only K17 can have objects erased, and only in the area of the token. K03 is not asked again. K17 learns before whose data that takes, as pseudonyms, because it knows the legal holds. Who follows the deletions, or compares what it cites, gets IDs, numbers, states and references, no names and no content.
- A change takes effect only with its entry in the evidence chain (I-03). If the transaction fails after the entry was written, the entry stands for a change without effect.
- `trust` cannot be set: it follows from who can write into the source (ADR-0037), and a wish for another value is refused.
