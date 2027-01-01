# K14 Kill switch: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k14-halt.openapi.yaml`](../../../contracts/k14-halt.openapi.yaml) with [`k14-halt.schemas.yaml`](../../../contracts/k14-halt.schemas.yaml), [`k14-events.asyncapi.yaml`](../../../contracts/k14-events.asyncapi.yaml), [`k14-errors.yaml`](../../../contracts/k14-errors.yaml); evidence types `k14.halt`, `k14.release`, `k14.journal.gap` in [`k13-event-types.operations.yaml`](../../../contracts/k13-event-types.operations.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Halt service | API, Raft state machine, state versions | Go, 3 nodes, `hashicorp/raft` with BoltDB log on local volumes |
| Watchers | Signs of life of K13 and K18; turn missing ones into system halts | Inside the halt service: every node listens, only the leader orders |
| Executor | Has open action tokens revoked at K19 and publishes the events (3.6) | Inside the halt service, leader only, idempotent, retried |
| Journal forwarder | Sends journal entries to K13; marks gaps | Inside the halt service, leader only |
| Client library | For crossings: poll or stream, cache, fail-closed timer, match a request against halts | Go and Rust |

There is one unit, `k14-halt`. It answers the component's main contract, so its certificate carries the name `k14` (K22 LLD 3); all nodes share this name.

---

## 2. Halt model

| Field | Content |
|---|---|
| id | UUIDv7 |
| scope | `installation`, `area`, `agent`, `tool`, `action_type`, `task`, `token`, `key`, `system` |
| target | See the table below; none for installation and system |
| reason | Code (`incident`, `misuse`, `test`, `report`, `other`; only from K14 itself `evidence_missing`, `keys_unavailable`, `state_lost`) and short text |
| authors | Pseudonyms of who ordered it and who confirmed it; `s-k21` for a rule, `s-k14` for K14 itself |
| effect | `stop` (all calls) or `read_only` (crossing 1 and 2 continue, crossing 3 halts) |
| state | See below |
| revision | A number that grows with every change of the halt, also with the first consent to its release; who confirms or releases it gives back the one they have seen (3.4) |
| times | created, since (when it came into force, the last time if it has come back), confirm until, observation until, released |
| returned | Why it came back from its observation the last time: another halt with its ID, an anomaly with what it is about, or the signal of a system halt that is missing again |

```mermaid
stateDiagram-v2
  [*] --> pending: installation, first person
  [*] --> active: every other order
  pending --> active: second person within 10 minutes
  pending --> lapsed: nobody confirmed
  active --> observation: released, or the signal of a system halt is back
  observation --> active: new halt or anomaly, or the signal is missing again
  observation --> released: time is over
```

Only `active` and `observation` stop anything, and only they are in the state that components see; that state names no people and carries no texts. In observation the effect is `read_only`, whatever was ordered.

A front agent (ADR-0027) is halted with scope `agent`; the whole external entry with scope `area` on the "public front" area. A halt ends running calls of the front agent: `k01-voice` plays a fixed message and hands the caller to a person; hand-over runs in K07 are not halted with the agent (ADR-0029). A request is halted if any halt in force matches it: installation or system; its area; its agent (`act`); the tool or action type it uses; its run; its token; the key it needs. Matching is done in the client library from the state snapshot, so crossings do not call K14 per request.

**What a target is compared with.** A halt with a wrong target is in force and stops nothing, which is the worst that can happen in an emergency. K14 cannot know whether there is such an agent or tool. But it refuses a target whose form cannot be one of its scope (`k14.invalid.request`), and K01 looks whether an agent or a tool is there (K01 LLD part 4, 3.3).

| Scope | Target | What it is compared with | What is refused |
|---|---|---|---|
| `area` | ID of the area | The area of the token, or of a background job | – ; the rules of K03 let people halt only their own area |
| `agent` | Pseudonym `a-…` | Every agent in the actor chain of the token (`act`) | Everything else, also the ID of its entry in K04 |
| `tool` | ID of the tool, which is the subject of its entry in K04 (K04 LLD 2.3) | The tool of the declaration, the action token and the guardian (K11, K19, K20). A halt names a tool without its version and covers all of them | A version, and the ID of the entry in K04: a halt with it would stop nothing |
| `action_type` | Type from `k11.action-types.v1` or from a package, e.g. `mail.send` | The type of the action at K11, K19 and K20, and the action or its type in a question to K03 | Everything that is not of this form, also the access modes of K03 such as `read` |
| `task` | The run | The run of the call | Everything but a UUIDv7. The ID of a session or a task has the same form, so nobody can refuse it: whoever offers tasks offers their run |
| `token` | `jti` of an access token or an action token | The access token of the call; the action token at K11, K19 and K20 | Everything but a UUIDv7 |
| `key` | Key with its version, e.g. `k19.action-token/k19@3` | The keys of K18; the key that signed the action token at K19 and K20 | A key without its version |

**Limits.** At most 2,000 halts that are not over, so that the state stays below the 4 MiB a client reads; an order beyond that is refused with `k14.conflict.halt_limit`, except for the installation. A halt that is over is kept for 90 days, the last 1,000 of them; the evidence chain keeps its entries longer.

---

## 3. Flows

### 3.1 State distribution

- `GET /v1/state` returns all halts in force and a version that only grows (ETag); `GET /v1/state/stream` sends the same as Server-Sent Events: an event `state` at the start and on every change, and an event `keepalive` with the current version every 5 s.
- Crossings (K01, K05, K09, K10, K11, K19, K20) and the components that check halts themselves (K03, K06, K07, K18) use the stream, falling back to polling every 2 s. If no current state (stream event, keep-alive or poll) arrives for **30 s**, the client library reports `halted` for every request (fail-closed).
- **A node never vouches for a state it cannot confirm.** Every node asks the leader twice per second, and the leader answers only after a majority has confirmed that it still leads. A node answers and sends only while its last confirmation is at most 3 s old; otherwise it answers `k14.halted.no_majority`, and after 8 s it ends its streams. So the election of a new leader (1 to 3 s) disturbs nobody, and a crossing that is cut off together with its node halts 33 s after the cut at the latest.
- **A caller gets away from such a node.** The name `k14` leads to all nodes, but a connection to one of them only. A node that cannot vouch therefore ends the connection with its answer, and the next call can reach another one. When a node is gone without a word, for example after a loss of power, the caller gives the connection up after 10 s of silence ([go-identity](../../../libs/go-identity/README.md)). In both cases a crossing has a current state again before it would have to halt.
- The version is the time of the last change in milliseconds, at least one more than the version before. It therefore also grows when all nodes were lost and a new cluster starts.

### 3.2 Halt

1. Somebody orders a halt:

   | Who | Scopes | What allows it |
   |---|---|---|
   | A person, through K01 | All except `system` | K03: action `halt.order` on the resource `HaltScope` with the ID `<scope>` or `<scope>/<target>` (K03 LLD 4.1). Its default rules allow it to the group `halt-operators`, and for the installation to `halt-installation` |
   | K21 by rule (stage 2) | `agent`, `tool`, `action_type` | Its certificate; there is no person and no token |
   | A watcher | `system` | K14 itself (3.5) |

   An agent orders and releases nothing, also not for a person: K14 refuses a token with an agent in it.
2. Raft commits it; the state version increases; the stream pushes it. Target: effective at all crossings within 2 s.
3. The executor starts the follow-ups (3.6); the journal entry goes to K13 (3.7).

**Remembered roles.** Stopping must not depend on K03. K14 therefore remembers for which scopes K03 has allowed a person to halt in their area; for the scope `area` that is only the person's own one. It learns this from every order, and with every look at the halts it asks K03 for all scopes; what it knows already it writes down again when it is a day old. If K03 gives no decision, a remembered role is enough to order, to confirm and to see halts; the evidence says `cached_role` and names the decision it comes from. A denial by K03 removes the role, and after 30 days without a new decision it is gone. A refused call is no missing decision: whoever is blocked at K02 gets no further with a role. A release never uses one.

**Who sees halts.** Whoever may order or release a halt sees it with its people and texts. The halts of K14 itself name nobody; whoever may order or release anything sees them. Whoever may do neither gets a refusal and no empty list, because that would say that nothing is halted.

The list has at most 200 halts in one answer, the newest first, but 2,000 can be in force and those that ended stay for 90 days. So it goes on after the last halt of a page (`before`), and the page that is not full is the last. New halts do not move a page, and neither does a halt that changes its state meanwhile. With a filter for a state, a halt before the cursor that changes into this state only now is on no later page; whoever needs it reads the first page again. Whoever may not see the halt after which the list is to go on gets a refusal; when it has been deleted meanwhile, the answer is 404 and the list starts anew.

**What a person may do.** `listHaltScopes` says which scopes a person may halt and which they may release, so that K01 offers nothing that will be refused. `area` means only their own. It is what K03 says at the moment about whole scopes; K03 decides about each order and release again. Without a decision of K03 the answer says so (`decided`), has the remembered roles, and nothing to release.

A repeat of an order with the same `Idempotency-Key` returns the halt it created; K14 keeps the keys for 24 hours.

### 3.3 Installation halt

Requires either two different people whom K03 allows to halt the installation (second confirmation within 10 minutes) or one of them plus a documented review reference. Until the second person has confirmed, the halt is `pending` and stops nothing. If the second person orders the same halt instead of confirming it, that is the confirmation: two people who act at the same moment must not wait for each other. The first person cannot be the second one as well (`k14.conflict.same_person`); they read that somebody else has to do it, not that they are not allowed to. The confirmation names the revision that the second person has seen. That costs them no time: nothing changes a halt that is `pending` except its confirmation and its end. K14 tells K15 what waits for a second person, here and in 3.4, and the alert `SecondPersonNeeded` calls the person on duty at once. A system halt needs neither and ends when its signal returns, after the observation phase.

### 3.4 Release and observation

1. People release an `active` halt with a justification, if K03 allows `halt.release`. For the installation two different people have to do so within 10 minutes; until then the halt stays `active`, and the longer of their two observation times counts.
2. K18 signs the release (key purpose `k14.release`, Ed25519 and ML-DSA-65) before it takes effect. The signed statement names the halt with its revision, its scope, target and effect, both people, the hashes of their justifications and the observation time. Without K18 a release waits (`k14.halted.keys`).
3. The halt moves to `observation` for a configurable time (default 15 min; installation 60 min): the effect becomes `read_only` and K15 watches error and rejection rates.
4. It returns to `active` when a new halt comes into force or K15 reports an anomaly for the same scope and target; for a halt of the installation any new halt and any anomaly counts. The release is then void.
5. Otherwise it is `released`; event `k14.observation.ended`.

**Nobody releases what they have not seen.** A halt that comes back is the same halt with the same ID, and perhaps for another reason than the one in front of the person. So every halt has a `revision`, and `releaseHalt` and `confirmHalt` need the one that the person has seen. Another one is the conflict `k14.conflict.halt_changed`, and nothing changes. The halt itself says since when it is in force and why it came back (`since`, `returned`), so that whoever looks again learns the new reason. Its `release` says who has already agreed, with which justification, and until when a second consent counts.

- **The replicated command decides,** on every node in the same way, not the node that took the call. That node looks as well, before it has K18 sign: nothing is signed for a release that cannot take effect. A command that is repeated because the leader was lost releases no halt that has come back in between.
- **The second person knows that they are it.** The consent of the first person to a release gives the halt a new revision, and so does its end after 10 minutes. Somebody with a page from before would otherwise end the halt while they believe that another person still has to agree, and without the words of the first one. They look again and agree to what is there now.
- **Two people cannot block each other.** If both agree in the same moment, one consent counts and the other person is refused once. The first consent stays for 10 minutes, so the second person can look and agree. K14 does not prepare their consent anew by itself: they have not seen what it would then mean. Who has agreed already and does so again gets `k14.conflict.same_person`, also from a page from before.
- **Ordering a halt needs no revision,** also when the order confirms a pending halt of the installation (3.3). Stopping must not wait for a look at the halts.
- **Why it came back** can be a halt that the person may not see. They get its ID and nothing else of it; `getHalt` refuses it.

### 3.5 Watchers

These are all things that K14 does by itself; its calls and entries for them have the purpose `system.halt`. The operator can shorten the times, never lengthen them; what happens then is fixed.

| What K14 sees | When | What it does | How it ends |
|---|---|---|---|
| K13 gives no sign of life: no heartbeat comes and it does not answer | 30 s (`EVIDENCE_SILENCE`, at least 15 s) | System halt `evidence_missing`, effect `stop` | K13 takes entries again → observation, then over |
| K13 says that it is halted, in an event or in an answer | At once | The same | The same |
| K18 does not answer, or answers that it is halted | 60 s (`KEYS_SILENCE`, at least 15 s) | System halt `keys_unavailable`, effect `read_only`: reads that need no new keys go on | K18 answers that it works → observation, then over |
| No heartbeat of K13 comes, but it answers that it works | 10 s | Nothing halts; the fault is one of the transport | The next heartbeat |
| K15 finds an anomaly | At once | A halt in observation returns to `active` (3.4) | People release it again |

- **Everything of that is visible:** in the log, in the list of halts with its reason, as an entry in the evidence chain and as an event. As long as something is missing, the health report of the node that asks says what and why.
- **A missing transport is not a missing component.** Heartbeats come over the event transport. When none has come for 10 s, K14 asks K13 directly every 5 s. Only when that fails too is there no sign of life.
- A sign of life counts for the time at which it was given. A heartbeat that was held up on its way says nothing about now.
- When a component is back, its halt moves to `observation` by itself, for the usual time (3.4); when it is missing again, the same halt returns to `active`.
- Every node hears the heartbeats, but only the leader asks, halts and ends a halt. After a start and after a change of the leader the times begin anew, because this node has not asked before.

### 3.6 Follow-ups and events

Every component that follows the state or the events acts by itself; K14 calls only where that is not so.

| Halt | What follows |
|---|---|
| `installation`, `area`, `agent` | K02 ends the runtimes of the agents it covers on the event `k14.halted`, and with them their grants, plans and step tokens ([K02 LLD part 5](../K02-identity/lld-agents.md), 3) |
| `installation`, `area`, `agent`, `tool`, `action_type`, `task`, `token` | K14 has K19 revoke the open action tokens, in an installation that has a K19 (stage 2) |
| `key` | K18 sees the halt in the state, locks the key and publishes `k18.key.locked`. K19 follows it and ends the open action tokens by this key; whoever else checks signatures learns it from the published keys ([K18 LLD](../K18-keys-package-operations/lld.md), 4.7) |
| `system` | Nothing: a component is missing, no right was misused |

**Tokens of people and components stay valid.** To revoke them would stop nothing that the halt does not stop already, because every crossing follows the state itself. It would last for seconds only: K02 gives out tokens during a halt, since people have to sign in to end it (3.9). And it would give the wrong answer, because a crossing checks the token before the halt and would say `forbidden` instead of `halted`. A token from before a halt therefore works again when the halt is over, for at most the rest of its 5 minutes; whoever has it could get a new one anyway. Who must lose the platform is disabled at the IDM (K02 LLD 6.4). A runtime is different: it lives for hours, and the agent would go on in the middle of its task.

K14 calls K19 on its own account, by its certificate and with the purpose `system.revocations`, in the run that caused the halt. If K19 does not take it, K14 tries again every 5 s until K19 has confirmed it or the halt is over: what was allowed after a halt must not be revoked because of it. Until then the halt shows the follow-up as open, and the health report of the leader says how many wait, since when and why. A halt that returns from its observation has its tokens revoked again.

The events tell what happened once: `k14.halted` when a halt comes into force or returns from observation, `k14.released`, `k14.observation.ended`. They wait in the replicated state until the transport has stored them, in the order of the changes and with their times; what waits is shown in the health report as well. No crossing relies on them.

### 3.7 Journal and evidence

- Every change of a halt and of a release is an entry of the journal, which is part of the replicated state: who caused it, when, what allowed it. The leader sends the entries to K13 in their order, each with the run and purpose of its cause and with its own key, so that a repeat changes nothing.
- Stopping comes first (K14-D4): a halt is in force before its entry is in the chain. If the first entry has waited longer than 30 s, `k14.journal.gap` stands before all that wait, as soon as K13 takes entries again: since when they had to wait, until when, and how many. Every entry that came late is behind exactly one such mark.
- If K13 does not take an entry, K14 tries again every 5 s, and all later ones wait: the chain has them in their order. K14 never leaves one out. The health report of the leader says how many wait, since when and why.
- A refused call is written to K13 before the answer, as at every component; without K13 it is answered with `k14.halted.evidence`.
- Texts that people write (reason, justification) never leave K14 except to people who may see the halt. The chain and the signed release carry their hashes.

### 3.8 Nodes

- The nodes talk to each other on a port of their own, over mTLS with `X25519MLKEM768`, and accept only the certificate name `k14` of the same installation. The port carries Raft's messages and three questions between the nodes: what a node knows of a cluster, how far the log is, and a command for the leader. A connection lives at most one hour, so that a revoked certificate loses its place.
- Every node takes orders and checks them; the leader puts them into the log and sets the time. Every command can be repeated without a second effect, so a node repeats it for up to 5 s when the leader is lost in between.
- **A node whose volume takes nothing counts as lost.** The volume hangs or is full: when a change has waited for 5 s, the node neither leads nor votes, vouches for nothing that it could not write, and says why. Raft alone would not notice it, because the heartbeats of a leader go on while its writes hang: no order would count, and everything would halt although two nodes are well. Such a leader therefore goes silent, so that the others elect another one. When its volume takes something again, the node comes back without a restart.
- Before a node shows halts to people or decides about one, it asks the leader how far the log is and waits until it has all of it. So nobody finds less than any node has confirmed before.
- **Forming a cluster is an explicit step.** A node without data waits for the others; it never forms a new cluster by itself, because an empty state would release everything. The operator allows it on every node until the same time, at most 24 hours ahead, and says why:

  | Permission | Who has to agree | How the cluster begins |
  |---|---|---|
  | `first-start` | All nodes: none has data | Without a halt |
  | `after-loss`, when the data of the nodes are gone | A majority of the nodes: none of them has data | With a halt of the installation (`stop`, reason `state_lost`), which two people release when they have checked what was halted before and the steps of a restore are done (K18 LLD 6.2) |

  A node that still has data of the lost cluster keeps the others from forming a new one; the operator takes its volume away first.
- **Every cluster has a name**, made of the reason and the end of the permission and the number of nodes. A node belongs to one cluster and takes no message of Raft from another, so a volume of the lost cluster that comes back changes nothing.
- **One node never counts for two.** Every message between the nodes names the node it is for, and the files on a volume name the node they belong to; a node refuses both when they are for another one. A mistake in the numbers or addresses of the nodes therefore stops the node, but gives nobody a false majority.
- **A node without data does not vote.** Raft assumes that no node loses its files; one that has lost them would help to elect a leader without the last halts. It votes again as soon as the leader has confirmed for the first time that it has everything. If the only other node with the last halts is away, K14 therefore has no leader and everything halts, instead of going on with an older set of halts.
- K14 is not restored from a backup: an old state would bring back an old set of halts. One node that has lost its volume gets everything from the others.
- The number and the names of the nodes are fixed when the cluster is formed; their addresses can change.
- A command that a node cannot read, because its file is damaged or a newer version wrote it, ends its part: it never vouches again and leaves the leadership to another node. The form of the commands therefore stays readable for the next version, and a command from before means what it meant then. The revision of a halt is the number of its changes, which the nodes have always counted, so all of them give the same one, whatever snapshot they began with. A command from before names no revision, and none is compared. `since` and `returned` are only shown, and nothing decides by them: for a halt that came into force before, they can be absent on one node and there on another.
- **The update to the halts with revisions goes one way.** All nodes of K14 are updated together, and K01 and K21 directly after them, while nothing is halted. There is no way back: a node of the version before can read neither the new log nor a new snapshot, so K14 would have no majority and everything would halt. This update is therefore not rolled back by itself (K18 LLD part 4, 6.1); if it fails, it is repaired forward.

  | Meanwhile | What people see |
  |---|---|
  | The nodes of K14 start | Everything halts until a majority is there again, as after every loss of the majority |
  | K14 is new, K01 is not | The halts do not show. Confirming and releasing are refused. An order is in force, although the person reads an error; a repeat with the same key orders no second one |
  | K14 is new, K21 is not | An order of K21 is in force, but K21 cannot use the answer. It files an incident that the halt has failed and repeats the order with the same key for up to 24 hours; once it is updated, the next repeat shows the halt as carried out |

  Every component still sees what is halted, because that state has not changed its form.
- **From then on a new form of the commands takes two versions:** the first one only reads it, and the next one writes it. So nodes can be updated one after the other, and one version back is possible.
- Every one to two hours a node writes a snapshot, keeps only the newest and empties the log before it. What K14 has deleted, such as the text of an old halt, so leaves its files; the file of the log can keep it in free pages until they are used again (section 7).

### 3.9 What has to work during a halt

A halted installation must be able to come back. During a halt of any scope, also `installation` and `system`, K14 needs: K01 to show the halts and to pass on confirmations and releases, K02 to issue a person's token for K14, K03 to decide `halt.order` and `halt.release`, K18 to sign `k14.release`, `k13.checkpoint` and K02's tokens and to open the sessions of K01 (`k01.data`), K13 to take entries, and K19 to revoke (L14-3). A halt of the key `k02.data` leaves this path open as well: K02 issues the token to everybody it knows already, and only somebody new has to wait (L14-8).

---

## 4. Operations and failure cases

**Nodes:** 3 (Raft), spread over zones where available; 5 are possible, a single one only for development.

**Latency:** a halt is effective at every crossing within 2 s (p99), and K19 has revoked as soon. Measured in CI with three nodes and nine crossings on one machine (50 orders), from the order of a person until a crossing refuses the call: half within 75 ms, 99 of 100 within 127 ms, the longest 129 ms; until K19 has revoked: half within 56 ms, the longest 121 ms. Both are checked against the 2 s in every run.

**K14 waits for nobody.** A node needs its certificate and its volume to start, and a majority of the nodes to vouch for the halts. When it is the first of all, components get the state from it all the same, and the watchers halt what cannot work until K13 and K18 are there.

What happens when something is missing:

| Missing | What K14 needs it for | What happens |
|---|---|---|
| One node, or it is cut off from the others | – | Nothing halts. A crossing that was connected to it takes another one, and a halt ordered in the meantime reaches it later: after 12 to 14 s in the same measurement, and in no case does it work longer than 30 s without a current state. An order without an answer is repeated with the same key. Replace the node, also with an empty volume, before another one is taken away |
| The volume of one node: it hangs or is full | Every change of a halt | The same (3.8). An order that meets a leader with such a volume waits until the others have another one: 3 s when the volume is full, 7 s when it hangs, measured with three nodes on one machine. It may have to be repeated with the same key |
| The majority | Every state and every order | No new orders possible (`k14.halted.no_majority`); crossings halt after 30 s (fail-closed); alert, because most nodes are not ready |
| K22 | At the start of a node its certificate; from then on a new one every 16 h and the revocation lists every 5 min | Nothing halts for at least 8 h. After 1 h without a list a node takes no connection with a certificate that it has not checked before (K22 LLD 5). Restart or replace no node in that time: it would get no certificate |
| K13 | Afterwards: to take the journal, and its signs of life. During a call: only to refuse it, because the reason comes first | Halts work, and `evidence_missing` stops everything at most 33 s after the last sign of life; journal queued and forwarded later, gap marked. K03 gives no decisions without K13, so what holds without K03 holds here too |
| K18 | During a release: two signatures. Otherwise its signs of life | Halts work; releases wait; `keys_unavailable` leaves only reads |
| K02 | During the call of a person: its keys, and its list of revocations, at most one minute old | For up to one minute people can halt, if need be with a remembered role; then K14 accepts no token any more. Components get the state as before, for that needs only certificates; watchers and rules go on (L14-1) |
| K01 | Every call of a person | People cannot order any more; everything else goes on (L14-1) |
| K03 | During the call of a person: the decision | Remembered roles for halting; releases need K03 |
| K19 | Afterwards: to revoke | Follow-ups wait and are shown at the halt and in the health report; K11 and K20 follow the state and stop anyway |
| Event transport | Afterwards: heartbeats of K13, findings of K15, the events of K14 | State and streams do not use it; events wait; K13 is asked directly; no finding of K15 brings a halt back from its observation (L14-7) |
| K15 | Afterwards: its findings during an observation | Observations end after their time although nobody has observed (L14-7) |

**What K15 gets** besides the measurements of every unit (K15 LLD 2.1):

- Every node that can vouch for the halts reports `halts.in-force` and `halts.age` for all scopes, also those with none, so an alert takes the highest number of all nodes. A node that cannot vouch is not ready and says nothing about halts: an old number would look like the current one.
- They report as well with `confirmations.waiting` how many halts of the installation, and how many releases, wait for a second person.
- The leader reports with `outbox.age` for how long the oldest entry (`journal`), event (`announcements`) or revocation (`revocations`) waits that its receiver does not take.

---

## 5. Security

| Threat | Countermeasure |
|---|---|
| Somebody stops the platform to harm the organisation | Role per scope from K03, two people or a documented review for the installation, limit of halts, every halt evidenced with what allowed it |
| Somebody ends a halt without being allowed to | Only people, only with a current decision of K03, two for the installation, signed by K18, observation afterwards; system halts cannot be released by anybody |
| Somebody releases a halt with a page from before it came back, or from before the first person agreed | The release names the revision they have seen; the replicated command refuses another one (3.4) |
| One person acts as two | The two pseudonyms must differ; K02 gives a person one pseudonym |
| An old state is taken for the current one | Majority confirms every answer (3.1); versions never go back; the client library refuses an older one |
| A foreign node, an old volume or a mistake in the settings brings another state | Only `k14` certificates of this installation; no cluster forms without the operator; a node takes nothing from another cluster, counts only for itself, and without data it does not vote (3.8) |
| A false sign of life keeps a dead evidence chain "alive" | Heartbeats come only from K13's subject, which only K13 may publish (ADR-0036); an answer comes from its certificate |
| Flood of orders or streams | Limits for body, calls at the same time, streams and halts |
| Texts about people | Seen only by people who may see the halt; never in events, logs, evidence or the state for components; deleted with the halt after 90 days |

---

## 6. Tests

Fail-closed timing (crossings halt after 30 s without state), all scopes matched correctly, installation halt two-person rule, observation return on anomaly, a release with a page from before the return, two releases at the same time on different nodes, a log of an earlier version, Raft leader loss during a halt, a node cut off from the majority, a node gone without a word, restart from disk, a node without its files, a volume that hangs or is full, of the leader and of another node, a volume of a lost cluster, K13 heartbeat loss → system halt → release after return, heartbeats lost with K13 alive → no halt, K02, K03 and K18 down, K14 started before all others, follow-up actions idempotent, gap in the journal. The time from an order until every crossing refuses the call is measured in every run, with all nodes and with one lost or cut off, and so is the time until K19 has revoked.

---

## 7. Deviations

| Rule | Deviation | Why |
|---|---|---|
| Data at rest is encrypted with keys of K18 (guideline 7.5) | The log and the snapshots of K14 are not | K14 must start and stop things without K18. The operator encrypts the volumes of the nodes; the texts are short, need no names, are deleted after 90 days and leave the files soon after (3.8) |

---

## 8. Open points

| No. | Point | Proposal |
|---|---|---|
| L14-1 | People reach K14 only through K01 and with a token of K02. When one of them is down, nobody can order a halt. A physical emergency button for on-premises sites would close this | A dedicated device with its own K22 certificate that can order a halt of the installation and nothing else; decide with the first customer |
| L14-2 | `read_only` effect for crossing 2 in an installation halt | Default continue; configurable |
| L14-3 | Settled: K02 (LLD 7.4), K03 (LLD 3.1), K18 (LLD 4.3) and K19 (`k19.action-token.v1`) keep their paths of 3.9 open during a halt, and K19 revokes for the certificate of K14 alone | – |
| L14-4 | K22 LLD 5 has K14 revoke the certificate of a component or connector that is halted. There is no scope for such a halt, and K22 revokes by the number of a certificate, which K14 does not know | New scope `component` with the name in the certificate, as soon as K22 can revoke by name |
| L14-5 | Signed releases are kept with their halt for 90 days, then only their hash is left in the evidence chain | Keep the signed statements as long as the entries, as part of the audit package |
| L14-6 | An alert calls the person on duty when a second person is needed (3.3). Those who may confirm are perhaps others, and they see it only in the list of halts | K01 shows it at once to everybody with the role |
| L14-7 | An observation (3.4) ends after its time also when nobody has observed: K15 is away, its findings do not get to K14, or it cannot compare yet because the installation is new. K14 does not notice it | K15 says regularly that it observes, as K13 says that it takes entries; an observation without that sign ends all the same, but the halt and its entry say `not observed`. Decide together with K15 |
| L14-8 | Settled: a halt of the key `k02.data` worked against its own release. As long as it is in force, K18 opens no names (K18 LLD 4.7), and K02 needed the key of its search index at every sign-in of somebody whom only their sign-ins keep up to date. So after about five minutes none of them could sign in | K02 lets known people in with the names it has and records that; groups, state and cut-offs are checked as always ([K02 LLD part 4](../K02-identity/lld-sign-in.md), 3). Whatever takes the platform from somebody gets through all the same (K02 LLD 8). Somebody new waits for the end of the halt |
