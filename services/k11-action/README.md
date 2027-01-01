# k11-action

## Purpose

Takes every action from its declaration through decision and approval to its receipt. Design: [HLD](../../docs/components/K11-action-gateway/hld.md), [LLD](../../docs/components/K11-action-gateway/lld.md).

An agent, a workflow or K12 declares an action and gets an action token, a denial, or the information that a person has to look at it first. Whoever has declared can read what has become of it, take it back, or have it carried out once with the action token. Whoever plans, tests or shows an action first can ask what K11 would say about it. Guardians get the rules in force, and people can read them. Every other operation still answers `k11.unavailable.not_built`: the decision of a person, also about an outcome that nobody knows, and the administration of rules (LLD 10).

`src/main.go` connects the parts, `src/api` answers the contract, and `src/config` reads the configuration. The rest:

| Package | Task |
|---|---|
| `actiontype` | The types of actions and the one form of their parameters, with its hashes (LLD 2) |
| `installation` | What is connected: targets, tools and the domains of the organisation (LLD 2.5) |
| `execution` | How an allowed action is carried out once at the most, what its outcome is, and who sees it (LLD 4) |
| `declaration` | What K11 decides about an action, in which order it asks whom, for which attempt of a plan step, and when an attempt is used up (LLD 3.1 and 3.5); what it would decide (LLD 3.6) |
| `referral` | Actions that wait for a person: what a confirmation is bound to and how long it counts (LLD 3.4) |
| `detect` | What the content of an action contains, as numbers and codes: account numbers, recipients, amounts and personal data (LLD 3.2) |
| `rulebook` | The rules: what the module of one may do, its tests, how the rules in force become one decision, and those of the product in `shipped`, which are the only ones in force so far. The library signs them for the installation and says who may read them (LLD 3.2) |
| `adapters/registry` | Asks K04 which tools are admitted, and reads their manifests (LLD 2.5) |
| `adapters/budget` | Reserves room in the limits of K16 for an action, and says whether the action has used it (LLD 3.1 and 4) |
| `adapters/tokens` | Signs the decision and gets the action token for it from K19 (LLD 3.3); reads the token when the agent brings it back, and has K19 use it up (LLD 4) |
| `adapters/receipts` | Signs what K11 is about to send (LLD 4) |
| `adapters/tools` | Hands actions to the adapters, the only units that reach tools, and says what their answers mean (LLD 4.1) |
| `adapters/guardians` | Hears from K20 which action tokens a guardian has stopped without sending anything (LLD 4) |
| `adapters/proofs` | Writes declarations and decisions into the evidence chain before they take effect |
| `adapters/neighbourstest` | Plays K04, K16, K19 and the adapters in the tests, each with its real contract; not in the program |
| `adapters/postgres` | Attempts, declarations, referrals, executions and rule documents in the unit's own database (LLD 6.2) |
| `adapters/journal` | What others hear of a change, sent after it: the events, the entries about what ends without a call, about outcomes and about rules, and what K16 has to count |
| `adapters/upkeep` | Ends attempts and referrals whose time is over (LLD 3.5), settles executions whose instance has stopped (4), and deletes what is older than 30 days (6.2) |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k11.action.v1` | 0.16 | provided |
| `k11.events.v1` | 0.9 | published; `k11.step.refused` not yet |
| `k11.action-types.v1` | 0.7 | embedded; the types of actions of the product |
| `k11.configuration.v1` | 0.2 | read; what the operator connects with K11 |
| `k11.rulebook.v1` | 0.3 | provided and embedded; what a module may call and what it sees |
| `k11.decision.v1` | 0.1 | signed; what K19 believes about an action |
| `k11.receipt.v1` | 0.3 | signed; what K11 sends, for guardians and tools |
| `k11.tool.v1` | 0.3 | called; the adapters |
| `k19.action-token-claims.v1` | – | read; what an action token says |
| `k02.identity.v1`, `k03.decision.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |
| `k04.registry.v1`, `k16.budget.v1`, `k19.action-token.v1` | – | called |
| `k04.events.v1` | – | watched |
| `k20.events.v1` | 0.6 | followed; the blocks of guardians |

## Run locally

The unit runs in a container with the other units of an installation. It needs a PostgreSQL database, the event transport, K22, K02, K03, K04, K13, K14, K16, K18 and K19. K20 is not needed to start.

## Test

`go test ./...` in this directory. The tests start PostgreSQL and the event transport in containers. Those of the program (`src/stage_test.go`) run the whole unit with both and with stand-ins for all other components; one of them checks every operation of its contracts. The normal form of parameters has to pass the corpus [`k11-parameter-corpus.yaml`](../../contracts/k11-parameter-corpus.yaml), and the detectors have to pass [`k11-detector-corpus.yaml`](../../contracts/k11-detector-corpus.yaml). K20 passes both with implementations of its own.

Whoever changes a rule in `src/domain/rulebook/shipped` adds the hash of its new version to the end of its list in `versions.json`; the test says which hash it is.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K11_`, and:

| Setting | Meaning |
|---|---|
| `MYCELVION_K11_K04_ADDRESS`, `MYCELVION_K11_K16_ADDRESS`, `MYCELVION_K11_K19_ADDRESS` | Addresses of the registry, the budget and the action tokens |
| `MYCELVION_K11_K11_ADAPTER_<PROTOCOL>_ADDRESS`, e.g. `MYCELVION_K11_K11_ADAPTER_REST_ADDRESS` | Address of an adapter. Each one that a tool in the configuration names needs its own, or the unit does not start |
| `MYCELVION_K11_CONFIGURATION_FILE` | The document of `k11.configuration.v1`: the domains of the organisation, the tools with their adapters and guardians, and the targets. [`tests/configuration.json`](tests/configuration.json) is an example. Only one tool can have a guardian for now, and the name of the guardian is `k20`; otherwise the unit does not start |

An action is only allowed when K03 has a policy for it, K04 has admitted the tool, the area has a limit in K16 for everything the action counts in, and the adapter of the tool runs and could send it. Nothing of that comes with the product.

## Operations

Health as in every unit. The report says when `events of actions`, `evidence of actions` or `limits of actions` wait because the event transport, K13 or K16 does not take them; they are sent later. One log line per request, without content. A request can have 8 MiB, because a file is declared with its content.

At its start the unit waits for `rules in force`: K18 has to sign every version of a rule that is new in the installation, and K13 has to take the entry about it. An older program than the rules in force ends with the error `a rule is in force that this program does not have`; start the version that the installation had before.

K11 waits 2 seconds for K04 and K16 and 10 seconds for K19 and for an adapter that says whether it could send an action. A decision and a dry run end after 30 seconds at the latest, or at the deadline of the caller, with `unavailable.deadline`. What is in the evidence chain by then is still stored, for three seconds more. Every two seconds the unit looks for attempts and referrals whose time is over, and for executions that nobody finishes.

An execution has two minutes at the latest, and at the end of the unit it gets only as long as every request. So a unit that stops while a tool is slow leaves an action behind whose outcome nobody knows. Another instance, or the next one, settles it after the two minutes as `unresolved`, or as `failed` when K19 says that its token was not used. Nothing is sent again. Whoever calls `execute` therefore has to wait a little longer than two minutes, or it sees a lost answer for an action that is done; the same request then gets the outcome.

| Message in the log | Meaning |
|---|---|
| `rules without an answer deny an action` | A rule has an error or takes longer than 250 ms. Its actions are denied until it is corrected |
| `an undecided declaration is blocked until its time is over` | K11 could not store that it has given up; the agent can declare again after 33 seconds at the latest |
| `an outcome is lost` | The database was not there until the end of the execution. The line has the execution and the `state` that the tool has answered; K11 itself will show it as `unresolved`, so whoever has to find out can read the answer here |
| `an action token that nobody has got lives until its end` | K19 could not withdraw it. Nobody has it, and it ends after three minutes at the latest |
| `k16 does not take what became of an action` | K16 has refused it, with the reason in the same line. With `commit` an action is missing in its limits; with `release` its room comes back when the reservation ends |
| `a guardian has stopped an action token that K11 does not know` | The declaration is not in the database, for example because an older one was restored. Nothing changes |
| `a guardian has spoken too late` | The second attempt of the step has begun, so the outcome of the first one stays unknown. The table `block` has the statement |
| `an outcome is in doubt` | The tool has answered an action, and its guardian says that it has never sent it. Look at the tool and at the entries `h.guardian` and `h.execution`: one of the two is wrong, or somebody reaches the tool past its guardian |
| `a guardian names a reason that no action can have` | K20 is newer than K11 or breaks its contract. The event is ignored, and the execution stays unresolved |
| `an action was not sent, because its token could not be used`, `… because of a halt after its token was used`, `an action was not sent by its adapter` | The execution is `failed`, and the same line says why. Nothing has reached the tool |
| `an adapter has not said what became of an action` | The execution is `unresolved`. Look at the tool |
| `upkeep fails and is tried again` | Attempts and referrals end later, executions of a stopped instance stay without an outcome (`abandoned executions`, usually because K19 does not answer), or nothing is deleted, as long as the cause lasts |

## Security notes

- A call needs the certificate of a consumer of the contract, and the token of the person or agent behind it where the contract says so.
- An agent never learns who or what has denied its action. The evidence chain has it, for those who may read it there.
- Only the principal and the agent of a declaration can read it or take it back; for everybody else it does not exist. The agent alone can have it executed, with the step token of the declaration. The principal sees an execution also without the agent, with the reason of a block.
- K11 has no credential of a tool and no way to one. It hands the action token and the receipt only to an adapter whose tool has a guardian or checks them itself.
- Whoever gets a rule document can check its hash and both signatures. A guardian does, so it never evaluates a rule that K11 has not signed.
- The unit keeps attempts, declarations, referrals and executions for 30 days: people and agents as pseudonyms, parameters as a hash. Action tokens, and what a person has to see of an action, are encrypted with `k11.data` (LLD 6.2).
- Rules are programs that people of the organisation write. They run in the evaluator of OPA with the functions the contract lists; it has no others for them, and none of these reaches out of the program. Each rule has 250 ms.
