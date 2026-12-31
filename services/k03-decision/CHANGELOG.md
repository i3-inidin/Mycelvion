# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Who administers policy sets, and who stops and releases, is decided by the shipped rules alone, in every area and also while the area halts. A proposal with rules about these actions is refused. So the administrators of an area whose policy sets are not those of the evidence chain put it right themselves; the list of policy sets tells them what is wrong.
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
