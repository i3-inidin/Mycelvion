# k03-decision

## Purpose

Decides who may do what to which resource, and records every decision before it leaves. Design: [HLD](../../docs/components/K03-access-decision/hld.md), [LLD](../../docs/components/K03-access-decision/lld.md).

It answers questions about one or many resources, also which models may get content, for people and for agents that act for a person or a service account. It hands out the catalogues, and leads the policy sets of areas from their proposal into force, in all instances together. Before that, a set can answer beside the rules in force to show what it would change. Afterwards it shows reviewers, and the person concerned, why a decision was made.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k03.decision.v1` | 0.19 | provided |
| `k03.events.v1` | 0.3 | published: steps of policy sets |
| `k03.policy-schema.v1` | 0.22 | built in, with the policy sets of `contracts/k03-policies/` |
| `k03.catalogues.v1` | 0.28 | built in |
| `k13.event-types.v1` | 0.59 | the entries `f.access`, `k03.decision.batch` and `k03.policy-set`; decisions are read back from the first, the steps of policy sets from the last |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called; the facts of K02 about principals, agents, delegations and steps of plans directly, the rest through [go-trust](../../libs/go-trust/README.md) |
| `k02.events.v1` | 0.4 | watched: people and revocations, also of agents, their instances and delegations |
| `k04.registry.v1` | 0.10 | called: is an agent or a model admitted in an area, and with which limits |
| `k04.events.v1` | 0.3 | watched: changed admissions |
| `k18.features.v1`, `k18.events.v1` | – | called and watched through [go-features](../../libs/go-features/README.md): the operator features that rules belong to |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K02, K13, K14, K18 and a PostgreSQL database of its own. Without K04 it starts and decides about everything but agents and models, and without the feature switches of K18 every operator feature is off.

## Test

`go test ./...` in this directory. The tests of the unit and of the store run a PostgreSQL server in a container, some also the event transport, so Docker must be there; what else belongs to an installation are the stand-ins of go-trust and go-features. On linux/amd64 one test downloads the pinned release of the Cedar CLI and compares it with cedar-go: every case of the contract, what fits the entity model, and 2,000 made-up questions.

The directory `src/domain/policy/generated/` holds copies of the policy sets and the entity model in `contracts/`. A test names the file to copy when one has changed.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)), of the operator features ([go-features](../../libs/go-features/README.md)) and of the database ([go-store](../../libs/go-store/README.md)), with the prefix `MYCELVION_K03_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K03_FACTS_ADDRESS` | `MYCELVION_K03_K02_ADDRESS` | Where K02 answers questions about people and agents, if not where it issues tokens |
| `MYCELVION_K03_K04_ADDRESS` | – | Where K04 says what is admitted |

## Operations

- Health as in every unit. The contract's own `health` says `halted` when the unit is not ready: every question ends in a halt then, except, if it only does not know the rules of areas for certain, who administers policy sets and who stops and releases. It says `degraded` when the unit decides but needs somebody, e.g. because the event transport is missing.
- Without the event transport a change of a person takes effect after ten seconds and that of an admission after a minute instead of at once, and the events about policy sets wait in the database.
- Without K04 every question of an agent and every one about a model ends in `k03.halted.provider` as soon as its last answer is too old, after a minute at most. Everything else goes on.
- The notice `features` in the health report means that the unit does not know which operator features are on. All of them are off then, so rules that belong to one do not apply.
- The unit waits for its database and for K13 at the start. Later it goes on without the database for 4.5 minutes, with the notice `database` in the health report: decisions need only what is in memory, but policy sets can neither be read nor changed. Then it is no longer ready and halts (`k03.halted.policy_version`), because another instance could have changed the rules (LLD 5.3). If you reach it nevertheless, it still decides who stops and releases (LLD 9).
- An activation waits up to ten seconds until every instance has loaded the version, and answers when none decides by the old rules any more. An instance that ends signs off. One that was killed counts as running for five minutes, and until then an activation answers `k03.halted.policy_version`; the cause in the log names the instance by the `id` it logs at its start (`follows the rules in force`).
- `the rules in force are not confirmed` in the log says why an instance cannot follow the others. The notice `rules of areas` names an area that halts, and why. If K18 does not answer about a new signature, the area goes on by itself as soon as it does.
- An instance that starts waits for K13 and, when an area has policy sets of its own, for K18. It does not start when its release cannot read a policy set that is in force (`cannot be read` in the log). Then go back to the release before, and let the policy administrators of the area replace the set before the next upgrade.
- The notice `rules without effect` names a version from an older release that says something about who administers policy sets or who stops and releases. That part does not count any more. Let the policy administrators of the area propose a version without it; the old one cannot come back by a rollback.
- `policy sets are not those of the evidence chain` in the log, and `k03.halted.consistency` in the answers, mean that somebody has changed the database, or that an older copy was restored (LLD 5.4). `no valid signature of K03` can also mean that the key `k03.policy` was halted. Then every area with policy sets of its own needs a new version of each of them. Ending the halt of the key does not bring these areas back, because K18 keeps a signing key locked (K18 LLD 4.7). The log and the notice `rules of areas` name the area and what the chain says instead. Only this area halts, also on instances that start. Keep a copy of the database and find out who had access. Then the policy administrators of the area put it right through K01, where the list of policy sets tells them what is wrong and on which version a new one has to be based. Or you restore the database to what the chain says; the area goes on by itself a minute later at most.
- `the evidence chain has lost entries, look whether this is still the right version of the area` in the log names a version in force from before a loss, at every start and when the unit learns of the loss. If the database was restored from the same backup as K13, a later version can be missing in both, and nothing else shows that; the same goes for a rejection. Let the policy administrators of the area look at the versions in force and at those that are approved, at once after two people have released the halt; during the halt nobody can (LLD 5.4). The line ends for a set when people put a version into force after the loss.
- The notice `comparison with the evidence chain` means that K13 does not answer when the unit looks for its own entries. Decisions go on by the rules of the last comparison, but until the notice is gone nobody would see that the database was changed, and no instance takes over other rules.
- The report about a policy set in shadow mode is up to ten seconds behind. If it counts many skipped decisions, the instances have too much to do to compare them; the answers do not suffer. The notice `versions in shadow mode` says why a version is not compared or its numbers cannot be written down.
- `a rule cannot be evaluated and denies` in the log is a defect of the named rule. It denies until the rule is changed.
- An agent that is denied everything after a new version of it was published still runs with the old one: K04 has admitted one version only, and the entry in the evidence says `agent_not_admitted`. A new session runs with the new version.
- One log line per request, without content. `go test -bench . ./src/domain/decision` measures a decision without the network.

## Security notes

- The baseline and the default set are part of the program, so the signature of the release covers them. The baseline only forbids; the unit does not start with one that does not.
- A rule that cannot be evaluated denies. Cedar itself skips it, which could turn a denial into an allow.
- What a caller says about a resource either fits the entity model completely, or K03 refuses the question. It never overlooks an attribute.
- Facts of K02 are used for ten seconds, counted from the question. Without current facts there is no decision.
- Who administers policy sets, and who stops and releases, is decided by the shipped rules alone (LLD 5.1). No set of an area can lock these people out or let others in, and they get an answer also while the area halts.
- An agent gets what the person may do, and of that what the delegation, the token of the step, the signed step and the admission of the version that runs all cover. These limits are code, and no policy set can change them.
- The token only names delegation, instance, step and requester. What they allow comes from K02 and K04, and a name that does not belong to the principal is a denial.
- A model is denied unless K04 has admitted it in the area of the question for the class of its content. No policy set can change that.
- A rule with an annotation K03 does not know is refused, so a misspelt `@feature` cannot switch a rule on for good. The same holds for a feature that K03 does not enforce.
- People see why a decision about their own request was made; everybody else needs the right to read the evidence of the area (LLD 10.1). An agent never learns a reason, not even for the person it acts for.
- Two people are behind every approved policy set, and the first of them is never the second. The rules themselves decide who may propose, read, approve and activate.
- K03 signs a policy set when it comes into force, and every instance checks the signature before it uses the rules.
- Which version is in force, and that two people have approved it, says the evidence chain and not the database. Every instance compares them at its start, with every change of the rules and once a minute (LLD 5.4).
- The database has the policy sets of areas with the pseudonyms of those who proposed and approved them, and the answers to proposals of the last day. Facts about people stay in memory for some seconds.
