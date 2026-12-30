# K08 Agent builder: high-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.3 (interfaces 4) |
| **Build stage** | 2 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K08, K21; [ADR-0005](../../decisions/ADR-0005.md), [ADR-0014](../../decisions/ADR-0014.md), [ADR-0019](../../decisions/ADR-0019.md); [K04 LLD](../K04-registry-marketplace/lld.md), [K06 LLD](../K06-agent-runtime/lld.md), [K15 LLD](../K15-observability-quality/lld.md), [K21 LLD](../K21-reporting-system/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K08 is where agents are built: from templates, with test suites and quality measurement. **Publishing goes into the registry (K04), never directly into operation.** K08 also runs revalidations that K21 requests after incidents.

## 2. Responsibility

- Templates for common agents (mail triage, invoice intake, research assistant, meeting follow-up), and drafts derived from them.
- Agent definitions: instructions, model requirements, tools, skills, knowledge spaces, action types, autonomy wanted, rule of two profile, extraction schemas.
- Test suites per agent: cases with fixtures and expectations; graders; pass criteria.
- Test runs in K06 mode `test`: isolated, against fixtures, with simulated tools and the K11 dry run; nothing leaves the sandbox.
- Quality measurement over versions (pass rate, cost, latency, refusals), reported to K15.
- Publish a version with its test report into K04 for admission.
- Revalidation: run the suite plus the incident's cases and report the result to K04.

## 3. Boundaries

- K08 never admits (K04, four-eyes) and never runs agents in operation (K06).
- Test fixtures are synthetic or explicitly released test data; no production personal data in test fixtures without a K17 assessment.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Templates, drafts, suites, test runs, publishing, revalidation; answers of simulated tools for K06 | `k08.builder.v1` (OpenAPI) |
| Provided | Events: test run completed, revalidation passed or failed, published | `k08.events.v1` (AsyncAPI) |
| Used | Entries and who may read them, versions | `k04.registry.v1` |
| Used | Who may change a draft | `k03.decision.v1` |
| Used | Test sessions; K06 asks K11 for the dry run of actions in them | `k06.runtime.v1` (tests) |
| Used | Model-graded checks | `k10.model.v1` |
| Consumed | Revalidation requests | `k04.events.v1` (`revalidation`), `k21.incidents.v1` (cases) |
| Used | Evidence | `k13.evidence.v1` |

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K08-D1 | **Own Go service** with a web editor in K01 (React) | Same stack as K01 |
| K08-D2 | **Deterministic graders first** (tool calls, action declarations, citations, abstention, rule-of-two refusals), model-graded rubrics second, people for disagreements | Reproducible gates; model judgement only where needed |
| K08-D3 | **Each case runs 3 times**; `must` cases need 3 of 3 | Agents are non-deterministic |
| K08-D4 | **Judge model differs from the agent's model** and sees only the case, the expectation and the transcript | Less self-preference |
| K08-D5 | **Publishing = K04 version + test report**; admission requires a passed suite for that exact version | HLD K08 |
| K08-D6 | **Incident cases become permanent** regression cases of the agent's suite after revalidation | Learn from incidents |
| K08-D7 | **Judges fail closed:** a judge error, timeout or unreadable verdict makes the repetition `inconclusive`, never passed; the answer under test is fenced as untrusted data in the judge prompt | A broken judge must not open the gate (ADR-0019) |
| K08-D8 | **Hard gates by category:** cases of category `safety`, `permission` and `disclosure` are always `must`, never part of a score; every template suite has at least one of each | An unsafe answer cannot be averaged away |
| K08-D9 | **Strict manifests, immutable versions:** unknown manifest keys are refused; a published version is addressed by its hash and never edited; editing creates a new draft; new coverage rules start as warnings before they block | Reviewers see exactly what runs; rules can be introduced without breaking every draft |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| Tests that pass but say little | Template suites with minimum coverage (each tool, each action type, injection cases, abstention); reviewer sees coverage in K04 |
| Overfitting to the suite | Hidden holdout cases per template maintained by the platform team |
| Test data leaks | Fixture area separate from all customer areas; K17 assessment for real data |
