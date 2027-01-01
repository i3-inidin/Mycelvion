# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Signals that no event had carried: step tokens that K05, K09, K10 or K11 refuse, in the same incident as the refusals of K02 about the agent; the obligation to review a legal hold, 14 days after its review date (`review_legal_hold_days`); reports of people about a component of the platform. An anomaly names its error code. Contracts `k21.incidents.v1` 0.6, `k21.configuration.v1` 0.2, `k05.events.v1` 0.4, `k09.events.v1` 0.3, `k10.events.v1` 0.3, `k11.events.v1` 0.8, `k17.events.v1` 0.4.
- Holder of personal data (`k17.holders.v1`): K17 gets what names a person who asks for their data, and what names them is erased with its proof. Contract `k21.incidents.v1` 0.5 (`exportIncidents`), evidence type `k21.erasure`, setting `MYCELVION_K21_K17_ADDRESS`.
- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Contracts `k21.incidents.v1` 0.3 (one incident with its signals, revalidation asked for by a person, obligations) and `k21.report.v1` 0.2 (events of an incident; signals are events of the component that noticed them).
- Configuration of the installation, contract `k21.configuration.v1` 0.1: rules, which take the place of those of the product, and the times until when something has to be done.
- Rules in force: every new or changed rule gets a version, which counts only with its proof in the evidence chain. Administrators and auditors read the rules; administrators propose further ones, which watch until the configuration has them.
- Signals from the events of K02, K06, K11, K12, K13, K15 and K20, grouped into incidents. Rules give the severity; every incident, escalation and consequence is proven and told, and notifications are handed to K01. Incidents open also while K13 is away; nothing is lost while the database or the event transport is.
- Those who answer for an agent (K02) or a tool (K04) are named on its incident and told. While K02 or K04 cannot say who they are, operations is told, and the unit asks again.
- People list, read, acknowledge and close incidents; K03 decides about each with its area and those who answer for it. K08 reads one incident with its signals on its own account.
- People report the behaviour of an agent or a tool. Nobody sees who did.
- Halts by rule: K14 is ordered to halt the agent, the tool or the action type. An order without an answer is a critical incident at once and is repeated with the same key; one that K14 refuses has failed. The incident says when somebody has released the halt.
- The unit goes on during a halt: it takes signals and reports, and does not ask K14 before each request.
- Obligation to renew an admission before its last day, with the days of the configuration (`renew_admission_days`).
- Obligations with the operation `listObligations`: acknowledge an incident, resolve an execution, reassign an agent, confirm a passed revalidation. What nobody has done in time is an incident. When an agent gets other people, its open incidents are theirs.
- Revalidation by rule or because a person asks for it: K04 is asked to block the agent, and the incident follows what K04 reports. Contracts `k21.incidents.v1` 0.4 (entry of the agent), `k21.report.v1` 0.2.1, `k21.errors.v1` 0.3 (an agent without an entry).
- An agent that K04 rightly does not block is no incident of its own: one that is not admitted does not run, and one from outside the platform has no tests. The incident says which it was. Somebody can ask for a revalidation again only after it has failed, because K04 takes an incident once. Contracts `k04.registry.v1` 0.8 (origin in the check of an admission), `k21.errors.v1` 0.4, `k21.incidents.v1` 0.4.1, `k21.report.v1` 0.2.2.

### Fixed

- An entry that waits for K13 during an update of the unit is sent with the version of its type with which it was made. Before, it got the number of the new version, whose fields it does not have.
