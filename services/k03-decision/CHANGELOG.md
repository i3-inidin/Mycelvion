# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Changed

- **Breaking:** a model gets only data of the classes that the purpose of the call has (`baseline.purpose.input-data-class`), and special categories of personal data (`personal-special`) go only to models at the location `local` (`baseline.model.special-data-local`). Until now only the classes of the model and of its admission counted. So an agent that acts for a person gets no model for restricted data any more, and neither does the assistant for a question with special data.
- **Breaking:** who administers policy sets, and who stops and releases, is decided by the shipped rules alone, in every area. What a policy set of an area says about `policy.read`, `policy.manage`, `policy.approve`, `halt.order` and `halt.release` does not count any more, also in versions that are already in force: neither a rule for or against somebody, nor a shipped rule that the set disables. A proposal, an activation or a rollback with that is refused. Before the upgrade:
  1. Give everybody who administers policy sets or stops in an area the role for it in the configuration of K02: `policy-admins`, `halt-operators`, or `halt-installation` for the whole installation. Rights that came from a rule of the area end with the upgrade, and bans of the area as well.
  2. Look for policy sets that name one of these actions, or that disable `default.policy.admins-manage`, `default.halt.operators`, `default.halt.installation` or `default.review.reviewers-read`, and put a version without that into force. Whatever is left is in the health report after the upgrade (`rules without effect`). A rule about all actions is not named there; it no longer counts for these five.
- `based_on` of a proposal names the version that the evidence chain has in force, also when the database has another one or none. Whoever names another one learns the right one.
- An area whose version in force has no valid signature of K03 halts with `k03.halted.consistency`, on all instances, and the list of policy sets says so. The unit starts nevertheless, so people can put the area right and release halts. Signatures are checked again once a minute: when the key `k03.policy` is halted, every area with policy sets of its own halts until it has new versions.

### Added

- The purpose `agent-test` for the models that the tests of agents ask. The baseline lets only components use models under it, with internal data at most.
- After a loss, when K13 has begun a new epoch, the steps of policy sets from the epochs before still count. An area halts when its version in the database is not the one that is left in the chain. **When the database has lost the same as the chain, for example because both come from one backup, the area no longer halts:** the version before counts again, and so does one whose rejection was lost. The log names every version in force from before the loss; the policy administrators check them before two people release the halt.
- The administrators of an area whose policy sets are not those of the evidence chain put it right themselves; the list of policy sets tells them what is wrong, also about a version that the database has lost.
- The unit compares its policy sets with the evidence chain: at the start, with every change of the rules, and once a minute. An area whose sets in the database are not those that two people have put into force halts (`k03.halted.consistency`); the others go on. After every switch the chain says which version is in force. A version that nobody has approved there cannot be activated, and its number is never given again.
- K02 can ask whether a version of a policy set is in force, and in which area, before it lets a service account act by its rules.
- Rights of the review role: the group `reviewers` reads policy sets, rule documents, registry entries and how data is processed, and nothing about people. The group `feature-admins` can switch the pilot mode.
- Questions of agents that act for a person or a service account: K02 says whether agent, instance, delegation and step are in order, K04 whether it has admitted the version that runs. The scopes of delegation and token, the signed step and the limits of the admission have to cover the question. A cut-off reported by K02 takes effect at once.
- A role that somebody has in one area counts only there. The configuration of K02 says which group has which role.
- Decisions about who administers the agents and service accounts of an area (`IdentityScope`).
- Rules that belong to an operator feature apply while it is on in the area. A switch counts from the next question on, and a feature whose state is unknown is off. A test of a policy set names the features that are on for it.
- Explanations: reviewers see the decisions of a run in their area, and people see why a decision about their own request was made, with the outcome of every step. The entries in the evidence name the decision.
- Questions about models: a person may use those that K04 has admitted in their area, for the data classes of the admission. What K04 says is used for a minute at most, and a reported change takes effect at once.
- Shadow mode: an approved policy set answers beside the rules in force without any effect, and a report counts what it would allow and deny, per action and rule.
- Policy sets of areas come into force and go back to an earlier version. All instances load a version first and then change the rules together; one that cannot be sure of the rules in force stops deciding. Whoever activated a version gets the answer when no instance decides by the old rules any more.
- Operations to list, read, propose, approve and reject policy sets of areas, kept in the unit's own database. A repeated proposal is one version, and every step reaches the other components as an event. Without the database, decisions go on.
- The way of a policy set from its proposal to approval or rejection: checks with the examples of the set and of the baseline, two people, evidence before every step.
- The unit: identity, contracts, halts, evidence and events.
- Decisions about one resource and about up to 1,000, the catalogues, health. Every decision is in the evidence before the answer leaves; K02's events drop outdated facts at once.
- The decision engine: the fixed order of checks for people, reasons, facts of K02 for at most ten seconds.
- The policies: entity model, shipped sets, combination per area and evaluation with cedar-go, compared with the reference implementation of Cedar.
