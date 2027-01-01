# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contracts, halts, evidence and events; its operations are not built yet.
- Definitions, test cases with conditions in the Common Expression Language, the cases that every agent gets, and what a complete test set has.
- Drafts: people begin, change, read and delete them as far as K04 and K03 allow. For a new agent K08 registers the entry in K04 first.
- Test sets of drafts, with the cases that K08 adds and with what a complete one still lacks.
- Grading: what the transcript of a test shows about each check of its case.
- Test runs: K06 runs every case several times, K08 answers the tools of the agent, grades the transcripts, proves the verdict and announces it.
- A draft that begins with a tested version takes over the test set of that version.
- A judge: a model that the agent itself does not use gives points for the rubrics of a case. The setting `MYCELVION_K08_JUDGES` names the models that may do that.
- Publishing: a draft that has passed its tests becomes a version in K04, and K08 announces it.
- Revalidations: when K04 blocks an agent because of an incident, K08 keeps that it has to be tested again, and says what follows from the signals that K21 has. The responsible person names the cases of the incident, K08 tests the version with them, and tells K04 how that has ended. The cases stay in every later test of the agent.
- Reviews: a person decides a case about which the judge has no usable opinion, or opinions that lie apart.
- Measurements for K15: how test runs end, and what waits for people.
- Templates: a draft can begin with a research assistant or with a mail triage, both with their tests. Whoever begins it says which knowledge space of the installation the template means.

### Changed

- `k08.builder.v1` 0.11: an agent gets its tools in a test as K04 has admitted them, with what it can read with each. Without an admission of a tool, or without a tool for one of its action types, no run begins (`k08.conflict.tools`). The report names the versions of the tools, and those with which the agent reads only in tests, because nobody can do that in operation yet. Publishing needs a run with the versions that are admitted then. **Breaking:** a call at the simulator names the reading operation.
- `k08.test-case.v1` 0.4: **breaking:** the response of a tool names the reading operation that it answers. A check can name one, and K08 warns about one that the tool does not have.
- `k08.builder.v1` 0.10: the report on a test run says what its tests do not show about the agent in operation, with the cases, and which models of the definition no test has used. The proof of the verdict covers it.
- `k08.test-case.v1` 0.3: a case can have the replies of the person for an agent that asks. **Breaking:** no case can expect a refusal by K03, because nobody asks K03 in a test, so such a check could never pass.
- K06 gets the purpose of the agent and the model of each test. All models of the definition take turns.
- A test in which no model has answered the agent is inconclusive. Before, an agent that had done nothing passed every case that only forbids something.
- `k08.builder.v1` 0.9: the report on a test run says how many runs of the same definition and cases have failed before.
- `k08.builder.v1` 0.8: a template says what it needs of the installation, and a new draft what the installation calls it.
- The test set of an agent to which the rule of two can refuse nothing no longer lacks a case of that rule.
- `k08.builder.v1` 0.7: a revalidation names the admission in K04, and it ends when K04 does not wait for the tests any more.
- `k08.builder.v1` 0.6: the report on a test run has the hashes of what was tested, so that its proof covers them.
- `k08.builder.v1` 0.5: a list of test runs has no reports, the report on a test that K06 has lost no hash of a transcript, and a case whose tests still run no result.
- `k08.builder.v1` 0.4: drafts belong to an entry of K04; answers for every operation; reviews, results of single cases, the simulator for K06, and the cases of a revalidation.

### Fixed

- The judge asks K10 under the purpose `agent-test`. K03 denies every model under `system.agent-test`, so no rubric could be judged.
