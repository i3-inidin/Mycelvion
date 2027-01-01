# 4. Documentation and comments

Documentation lives next to what it describes and changes in the same pull request (docs as code). Three levels, each with its own job:

| Level | Where | Answers |
|---|---|---|
| Design | `docs/` (HLD, LLD, ADR, contracts) | Why the component exists, what it decides, how it connects |
| Service | `services/<unit>/README.md`, `CHANGELOG.md` | How to build, run, test and operate this unit |
| Code | doc comments and comments | What a public item promises; why a non-obvious line is the way it is |

## 4.1 Design documents

- Behaviour that changes the contract, the data model, a sequence or a decision **MUST** update the LLD in the same pull request. A decision with consequences beyond one component gets an ADR.
- The head of a design document **MUST NOT** have a draft number or a list of changes; git keeps both. Two changes of the same document would meet in that line every time.
- Diagrams are Mermaid in Markdown, so they can be reviewed as text.
- Every LLD has a "Deviations" section once code exists, listing where the code knowingly differs from the design and why.

## 4.2 Service README

Every service and library README **MUST** have these headings, in this order, and nothing longer than it needs:

1. **Purpose:** one paragraph; link to the component HLD and LLD.
2. **Contracts:** provided and consumed contract identifiers with versions.
3. **Run locally:** the commands, nothing else.
4. **Test:** the commands; which tests need containers.
5. **Configuration:** table of environment variables with default and meaning.
6. **Operations:** health endpoints, metrics, alarms, key purposes used (K18).
7. **Security notes:** data classes handled, keys used, threats specific to this unit.

`CHANGELOG.md` follows *Keep a Changelog*; the version follows SemVer.

## 4.3 Doc comments

- Every file **MUST** start with a short header comment (one to three sentences): what the file is responsible for and, where it implements a design, the reference (`K18 LLD 4.2`).
- Every public item (type, function, method, constant, module) **MUST** have a doc comment in the format of its language: rustdoc `///`, Python docstrings (PEP 257, Google style), TSDoc `/** */`, Go doc comments.
- A doc comment states the contract of the item: what it does, its inputs and outputs, errors it returns, side effects, and invariants it relies on or guarantees. It does not narrate the implementation.
- Examples in doc comments **SHOULD** be runnable (doctests in Rust and Python, `Example` functions in Go).

## 4.4 Comments in code

Good code says *what* and *how*; comments say *why*.

- **DO** explain intent, constraints and non-obvious decisions: "Consume the nonce only after all other checks (ADR-0017), so a rejected request cannot burn a token."
- **DO** cite the design: invariant, ADR, LLD section, issue number.
- **DO** warn about traps: ordering, concurrency, timing, security assumptions.
- **DON'T** restate the code (`// increment counter`).
- **DON'T** leave commented-out code; git keeps history.
- **DON'T** write names, dates or change logs into comments; git and the changelog hold them.
- `TODO` and `FIXME` **MUST** carry an issue: `TODO(#42): replace polling with events.` A bare `TODO` fails review.
- Section comments that divide a file into parts are a sign the file should be split (chapter 2).

## 4.5 Logs and errors

- Log messages are English, short, lower case, without trailing punctuation, and use structured fields instead of string interpolation: `key rotated` with `key_ref`, `purpose`.
- Logs **MUST NOT** contain secrets, tokens, key material, personal data or content of documents and prompts (I-12, GDPR art. 5(1)(c)). Use IDs and hashes.
- Errors at contract boundaries are RFC 9457 problem details as defined in the interface catalogue; the `detail` text is written for the caller, not for the developer.
