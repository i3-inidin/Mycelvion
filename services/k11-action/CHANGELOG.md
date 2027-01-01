# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events.
- Declarations can be made, read and withdrawn: `declare`, `getDeclaration` and `withdrawDeclaration` of `k11.action.v1`. The unit has a database and a configuration, and calls K03, K04, K16, K18 and K19. The other operations are not built yet.
- Errors of its own, callers per operation, and the exact forms of declarations, referrals and rules (`k11.action.v1` 0.8).
- The configuration of an installation: its domains, its tools with their adapters and guardians, and its targets (`k11.configuration.v1` 0.1).
- The types of actions and the normal form of parameters with its hashes, checked against the corpus K20 passes too.
- Detectors for account numbers in five forms, recipients outside the organisation, amounts of money and personal data, checked against a corpus for K20 as well.
- The check of a rule document: what its module in Rego may define, read and call, and its tests (`k11.rulebook.v1` 0.2). No operation uses it yet.
- The combination of the rules in force into one decision, and five rules of the product: about account numbers, open invoices, recipients outside, large payments and repeated attempts. They are in force in every area, as the only ones so far.
- The rules for the attempts of a plan step and for referrals: an attempt gets one action token at most, a second one follows only a first one that did nothing or whose tool does the same request only once, and a confirmation is about exactly one action.
- The decision about a declaration in its fixed order: validation, K03, K16, rulebook, person, K19. The first one that says no ends it, and whoever cannot answer leaves it open and nothing allowed.
- The database for attempts, declarations and referrals, with the events `k11.referral.changed` and `k11.content.rejected`.
- Attempts and referrals end with their time and are proven, and everything is deleted after 30 days.
- The questions to K04, K16 and K19, the decision that K11 signs for K19, and the entries about declarations and decisions, with stand-ins for all three components.
- The rules of an execution: everything is checked before the action token is used up, then the action is sent once at the most, and a lost answer is `unresolved`.
- The database for executions: an action begins once, and its first outcome counts. With the outcome go the entries `h.execution` and `t.step`, the events `k11.execution.done` and `k11.execution.unresolved`, and the commit or the release at K16.
- The rules of the product come into force once in every installation, signed and proven. Guardians get those in force and people can read them: `listRuleDocuments` and `getRuleDocument`.
- The way of an execution to others: the action token is read and used up at K19, what is sent gets a receipt with two signatures, and the adapter of the tool gets the action (`k11.tool.v1` 0.3). Before the token is used the adapter says whether it could send this action; if not, `execute` will answer `422` or `501` (`k11.action.v1` 0.12.1).
- `evaluateDeclaration` of `k11.action.v1`: what K11 would say about an action, with its parameters in the form in which they will be declared and their hash, so that a person can decide about exactly that action in a workflow. Trying another version of a rule is not built yet.
- K11 follows the blocks of guardians (`k20.events.v1`) and keeps those that prove that nothing was sent. An execution becomes `blocked` with one, also when its outcome was unknown before (`k11.events.v1` 0.9: `resolved_as` has the value `blocked`; there, in `k11.action.v1` 0.11 and in `h.execution`, `resolved_by` has the value `guardian`). When the tool has confirmed what its guardian has never sent, nobody can try again before somebody has looked.
- `k11.configuration.v1` 0.2: only one tool can have a guardian, whose name is `k20`. The unit does not start with a second one, because it could not tell which of two guardians has reported a block, or with another name, because it would never find the events.
- Allowed actions are carried out: `execute` sends an action once at the most over the adapter of its tool, and `getExecution` says what became of it (`k11.action.v1` 0.15). The same request gets the same outcome, or `conflict.execution_running` while the first one is at work (`k11.errors.v1` 0.5). When an instance stops on the way, another one settles the execution. The unit needs the address of every adapter in its configuration.
- `h.decision` names the entries of K03 and K16 with the answers it rests on (`k13.event-types.v1` 0.71).

### Fixed

- The unit does not start with a target whose resource no action could ever name, because it is not in the Unicode form NFC.
- What no request to the tool can hold showed only at the execution and cost the agent one of its two attempts. Now K11 asks the adapter at the declaration and in the dry run, before there is a token or a question to a person, and the attempt stays open (`k11.action.v1` 0.16).
- A dry run for an agent in a test took it for a person who acts alone: nobody compared its autonomy with that of the tool, the rules saw the purpose of the test, and the answer did not say so. Now K06 has to say both (`under_test`), and the answer names `agent` in `unchecked` when a rule looks at it (`k11.action.v1` 0.14).
- A second attempt that did nothing no longer says that its step has failed when nobody knows what the first one did: it ends as `unresolved`.
- After an outcome that nobody knows, a second attempt has to use the same version of the same tool for the same type of action. Another version may not know the key of the first attempt, and the target could do the same twice.
- After an emergency rotation of the key of K19, K11 refused action tokens by the new key for up to a minute. Now it reads the keys again first, and halts when K18 does not answer.
- No ticket leaves K11 whose requester the tool does not learn: `ticket.create` is denied with the reason `requester_unknown` until K11 can tell the tool who it is.
- No action reaches a target of the principal's own (`self`) as long as its adapter does not learn who that is: it is denied with the reason `owner_unknown` (`k11.action.v1` 0.13).
- A declaration of a service account for a target `self` names no owner. K03 knows only people as owners and refused the question, so the agent got an internal error instead of a decision.
- An entry that waits for K13 during an update of the unit is sent with the version of its type with which it was made. Before, it got the number of the new version, whose fields it does not have.
- A decision and a dry run really end after 30 seconds, with `unavailable.deadline`. Before, only what one component was asked had an end, and the whole could take longer than its caller waited. A decision that is already in the evidence chain is stored even when time ends right then; before, the attempt stayed open and was decided once more.

### Changed

- `k11.action.v1` 0.12: K07 may ask for a dry run, its answer has the parameters, and the tool has to be named. The answer names the reason of a denial by the validation, and with `unchecked` what the dry run did not know: the autonomy of the agent, the class of the data, what K03 decides, and when the action is declared. `deny` holds for every value of what is missing. A rule without enough time is an error in a dry run and no `deny` (`k11.errors.v1` 0.4).
- K07 learns from a declaration, too, which step denied it, why, and which rules had a say. The program of an agent still learns only `deny`.
- A list of rule documents leaves out their tests; a proposal and the answer about one version always have them (`k11.action.v1` 0.10, `k11.rulebook.v1` 0.3).
- `k11.action.v1` 0.9: the version of a tool has the form K04 gives it, the answer names the entry that ends the attempt (`step_evidence`), and a declaration has no member `task` any more, because nothing read it.
- `k11.events.v1` 0.7: agents, tools, types of actions and the reason of a block have the forms of the contracts they come from.
- Every type of action counts in a limit of K16; `payment.approve` had none (`k11.action-types.v1` 0.6).
