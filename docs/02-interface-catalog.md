# Mycelvion interface catalogue

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 1.12 (versions of evidence types, and a new caller that meets an older provider, section 2; draft 1.11: test sets and quality runs of K15; versions of drafts, what breaks and how CI checks it, sections 2 and 6; names in telemetry `k15.telemetry.v1`; consumers of `k18.key-service.v1` per key catalogue; consumers per operation, reasons of refusals in the evidence chain; error chain, error catalogues and deadlines, ADR-0042; caller authentication per operation and `k18.secrets.v1`, ADR-0038; consumer lists aligned with the contract files and the LLDs; event transport NATS JetStream, ADR-0036; voice contracts and speech calls of `k01-voice`, ADR-0029; trust model of ADR-0020; K22 added) |
| **Sources** | [High-level design 0.3](01-high-level-design.md), I-01, I-03, I-21; [ADR-0001](decisions/ADR-0001.md), [ADR-0017](decisions/ADR-0017.md), [ADR-0020](decisions/ADR-0020.md), [ADR-0021](decisions/ADR-0021.md) |
| **Contracts** | Directory [`contracts/`](../contracts/) |

Every connection between components is described here as a contract before code is written (I-21). The catalogue defines *how* contracts are written (sections 1 to 6) and lists *which* contracts exist (section 7). The content of a contract is in the LLD of the providing component and as a machine-readable file in `contracts/`.

---

## 1. Formats

| Kind of connection | Format | When |
|---|---|---|
| Synchronous calls | **OpenAPI 3.1** (HTTP/JSON) | Default for all calls between components and to the outside |
| High-load synchronous calls | **Protobuf/gRPC** | Only if the LLD justifies a latency or throughput requirement. The same operation then also exists in OpenAPI so that tooling can read it. |
| Events | **AsyncAPI 3.1**, envelope **CloudEvents 1.0**, carried by **NATS JetStream** (ADR-0036) | Everything a component reports without waiting for an answer |
| Data types | **JSON Schema 2020-12** | Common types in [`contracts/common.yaml`](../contracts/common.yaml); OpenAPI and AsyncAPI reference them |
| Agents and tools | **MCP**, A2A | Only at K01 (access) and behind K11 (tools) |

One contract is one file per component and interface: `contracts/<kNN>-<name>.<openapi|asyncapi>.yaml`. Protobuf files follow the package layout that `buf` expects: `contracts/proto/mycelvion/<kNN>/v<major>/<name>.proto`.

## 2. Identifier and versioning

- Every contract has an identifier of the form `<component>.<interface>.v<major>`, e.g. `k18.key-service.v1`. It is stored in `info.x-mycelvion-contract`, in files without `info` at the top.
- The document version follows SemVer. It stands in `info.version` or, in catalogues, in `version`; JSON Schema and Cedar have no field for it, there the text says "Version 0.3.0.".
- A **breaking change** increases the major version and gets a new path (`/v2/…`). The old major version stays alongside the new one for at least one release (n-1), so updates remain reversible (ADR-0002). In `contracts/` it is a second file with its own identifier.
- **Below 1.0 a contract is a draft:** a breaking change raises its minor version and keeps its path. A contract becomes 1.0.0 when it is accepted (section 7).
- Non-breaking are: new optional fields, new operations, new error codes within existing classes. Receivers ignore unknown fields. Where a schema closes an object (`additionalProperties: false`), its receivers refuse unknown fields, so a new field breaks those that hold the old version.
- **Calls** break when a request the old version allows is refused, or when an answer holds what the old version does not know. **Events and documents** are kept, and they are read by older and by newer versions; they break in both directions. For evidence types only the writers count: K13 has to accept what the old version allows, and one release ahead what the next version allows ([K13 LLD 2.2](components/K13-evidence-chain/lld.md)). A caller, a writer or a consumer that is no longer listed breaks as well.
- **A new caller meets an older provider** during every update and after a rollback, because the units change one by one. It can then call an operation that the provider does not have yet. For the caller that is a provider that does not answer: it waits, or ends with the error that it has for this, and says what is missing. It never takes it for a "no", for an empty result or for a contradiction. A provider answers an unknown operation with `<component>.invalid.not_found`, as it does for an unknown object. So a new operation whose caller acts upon "there is none" says that in its answer and not with this code.
- The common types (`common.yaml`) have a version of their own. A change to one of them counts there and not in every contract that uses it.
- Every component checks in CI that its code fulfils the contract version it declares (Keyportis pattern). A contract without a test counts as not fulfilled.
- A contract above 500 lines keeps its data types in `<kNN>-<name>.schemas.yaml` (JSON Schema `$defs`) and, if still too long, groups of path items in `<kNN>-<name>.<group>.yaml`, both next to it and versioned with it (guideline 2.2).

## 3. Mandatory context of every call (I-01)

| Element | Transport | Content |
|---|---|---|
| Calling component | mTLS (TLS 1.3, key exchange `X25519MLKEM768` only) with an ML-DSA-65 certificate from K22 | SPIFFE-style ID `spiffe://<installation>/<component>` |
| Identity and principal | `Authorization: Bearer <access token>` (K02), bound to the caller's key (DPoP); only when a person or agent is behind the call | `sub` = person, `act` = agent or service, audience exactly this component; for agents a single-use step token with claim `stp` (ADR-0020) |
| Purpose | Header `Mycelvion-Purpose` | Value from the K03 purpose catalogue ([`k03-catalogues.yaml`](../contracts/k03-catalogues.yaml)) |
| Run | Header `Mycelvion-Run` | UUIDv7 of the run (question, action or background job) |
| Tracing | `traceparent` (W3C Trace Context) | For K15; contains no content |

Component calls without a person or agent behind them (e.g. K13 writing to K18, indexing) carry only the certificate identity and a purpose from the `system.*` class; the callee decides by the certificate. The one exception with another purpose is speech for the phone agent: `k01-voice` calls K10 `transcribe` and `speak` with its certificate, purpose `customer-service` and the header `Mycelvion-Requester` (the external party's `x-` pseudonym, for evidence only); K10 accepts these task types from no other caller (ADR-0029). No component requires a credential that it, or a component depending on it, issues (I-23). An agent never holds a credential for a source, model or target: it brings its step token, and the crossing (K09, K10, K11) consumes it once and acts with its own credential (I-22). A component rejects calls without this context.

Every OpenAPI contract declares both schemes, `mtls` and `accessToken`, and states per operation which it needs (ADR-0038): *person or agent* `[{mtls, accessToken}]` (the default), *component* `[{mtls}]`, or *either* `[{mtls}, {mtls, accessToken}]` where a component acts on its own account and forwards a token only when a person or agent is behind the call. The trust kernel never needs a K02 token for a component call: K13 writes and the K14 halt state are *either*; K18 and K22 decide by certificate.

K01 has callers **from outside**, without a certificate of the installation. Its contracts name how they prove themselves: a browser with the cookie of a session (`session`, with `csrf` for a request that changes something), a person's own program with an access token alone (`accessToken`). For them K01 makes the whole context itself; purpose, run and trace that such a caller sends are not read (K01 LLD part 4).

Whoever shows no proof there learns only how to go on, for example where to sign in. An operation without any proof (`security: []`) that nevertheless gives something, because it is the same for everybody, says so with `x-mycelvion-public: true`. The files of the web application are an example. A success for a stranger at any other operation is a gap, and the check of the wiring finds it.

Post-quantum rules (coding guideline 7, ADR-0018): there is no classical fallback between components; a handshake with another group fails. Tokens and DPoP proofs are signed with ML-DSA-65 and are several kilobytes each, so every component and proxy accepts request headers of at least **64 KB** in total and **16 KB** per header.

## 4. Common types

Defined in [`contracts/common.yaml`](../contracts/common.yaml):

| Type | Definition |
|---|---|
| `Id` | UUIDv7 (RFC 9562), time-sortable |
| `Timestamp` | RFC 3339 in UTC, milliseconds |
| `Hash` | Prefixed with the algorithm: `sha256:<hex>`; default SHA-256 |
| `Signature` | JWS (RFC 7515), compact or detached; tokens with ML-DSA-65 |
| `SignatureSet` | Dual signature (classical **and** ML-DSA-65) as JWS JSON serialization, for everything verified longer than a year: receipts, rule documents, policies, journal sections, destruction certificates (K18 LLD 4.11); `SignatureSetHeader` is its base64url form for headers |
| `KeyRef` | `<purpose>/<key>@<version>`, never the key itself |
| `Area` | ID of an area within the installation (I-15) |
| `EvidenceRef` | Sequence number and hash of the entry in K13 |
| `EvidenceRefForm` | The same as one string `<sequence>@<hash>`, for form fields and headers (ADR-0038) |
| `Problem` | Errors per RFC 9457 (see 5), with `ProblemOrigin` and `ProblemHop` for errors that were passed on |

**Open:** the pattern of `Hash`, and of the hash in `EvidenceRefForm`, takes any number of digits, e.g. `sha256:a`. The libraries take only the length that belongs to the algorithm, so a value can fit the contract and still be refused. The pattern should fix the length for each algorithm. That changes `common.yaml` and every generated copy of it.

## 5. Errors and denials

- Errors are returned as `application/problem+json` per RFC 9457, with the additional fields `code` (stable, machine-readable, form `<component>.<class>.<reason>`), `evidence` (reference to the K13 entry) and `retryable` (true or false).
- **Uniform denial to the outside:** whoever is denied only learns the class (`forbidden`, `halted`, `invalid`, `unavailable`). The exact reason is in the evidence chain (Keyportis pattern). A denial thus reveals nothing about rights or rules. If no other entry of the component holds the reason, it writes `system.refused` before it answers; the error catalogue says for which codes (`evidence`). Only the operation for the health of a unit (`k18.unit-health.v1`) writes none, because it answers without the trust kernel.
- **Halting is not denying** (ADR-0014): if a dependency fails, the component answers `halted` (HTTP 503) with `retryable: true`. It never falls back to "allow".
- **Error chain** (ADR-0042): a component that ends its call because a provider failed keeps the first cause in `origin` and adds one entry to `hops`. K01 removes both before an answer leaves the installation.
- **Error catalogue** (ADR-0042): the codes a component can return are listed in `contracts/<kNN>-errors.yaml` and in the shared [`error-reasons.yaml`](../contracts/error-reasons.yaml), each with its status, its one reaction (`abort`, `halt`, `wait_once`, `queue`, `person`), the message key for the person and the text for the administrator. Other codes are not returned.
- **Answers are checked too:** the caller checks every answer against the contract and never uses one that does not match (`internal.bad_response`).
- **Deadline** (ADR-0042): the header `Mycelvion-Deadline` (RFC 3339, UTC) says until when the caller can use the answer. A component that cannot finish in time does not start (`unavailable.deadline`).

## 6. CI checks

- All contracts are linted (Spectral for OpenAPI and AsyncAPI, `buf lint` for Protobuf).
- A breaking change without the version of section 2 fails. Every pull request is compared with its base: OpenAPI by `oasdiff`, Protobuf by `buf breaking`, everything else by `tools/contracts/compatibility.py`. The summary of the job lists what breaks in which contract. What cannot be judged, such as another pattern, counts as breaking.
- Every contract names its identifier, its version and its consumers, and every operation names its callers in one of the forms of section 3 (`tools/contracts/declarations.py`).
- **Streams** (`text/event-stream`) list their events with `x-mycelvion-events` at the media type: name and schema of the data. Provider and caller check every event against it. A stream that can fail after it has begun has the event `error` with a `Problem`; it is the last one, and its reason goes into the evidence chain like that of any error answer. A halt ends a running stream too.
- Every contract lists its consumers (`x-mycelvion-consumers`). An operation that only some of them may call, or more than them, states its own list; it then counts instead of the contract's. The provider refuses every other component (`forbidden.edge`). The name of a component, such as `k09`, stands for all of its units. It never stands for the units that people and systems outside the organisation reach: `k01-front`, `k01-voice` and the voice adapters `k01-voice-<family>` (together `k01-voices`). A list of consumers, or of writers of an evidence type, has to name each of these itself, so nothing that is meant for the entry of the organisation's people opens for strangers by mistake. An evidence type with `exact: true` is narrower: its writers are names of units, and no other unit of the component may write it (K13 LLD 2.2). One contract test per consumer runs against the providing component.

---

## 7. List of contracts

Status: **draft** (described in the LLD, file exists), **planned** (derived from the HLD, no LLD yet), **accepted** (implemented and tested).

| Identifier | Provider | Consumers | Format | Status |
|---|---|---|---|---|
| `errors.catalogue.v1`, `errors.reasons.v1` (format of the error catalogues, reasons every component has) | all | all | JSON Schema, YAML | draft, [schema](../contracts/error-catalogue.schema.yaml), [reasons](../contracts/error-reasons.yaml) |
| `<kNN>.errors.v1` (the codes a component returns besides the shared reasons) | each component | all | YAML catalogue | draft, `contracts/<kNN>-errors.yaml`; the file comes with the first unit of the component |
| `k22.certificates.v1` (enrolment, renewal, trust bundle, revocation lists; subset of the Catenarch API) | K22 | all | OpenAPI | draft, [file](../contracts/k22-certificates.openapi.yaml) |
| `k18.key-service.v1` | K18 | K01, K02, K03, K04, K05, K06, K07, K09, K11, K12, K13, K14, K17, K18, K19, K20 | OpenAPI | draft, [file](../contracts/k18-key-service.openapi.yaml) |
| `k18.verification-keys.v1` (JWKS) | K18 | all verifiers, K20, target systems | OpenAPI | draft, in the same file |
| `k18.key-rules.v1` (purposes, who may use them, life of their keys) | K18 | K18, all users of keys | YAML catalogue | draft, [file](../contracts/k18-key-rules.yaml) |
| `k18.events.v1` | K18 | K01, `k01-front`, `k01-voice`, K02, K03, K04, K06, K09, K10, K11, K13, K14, K15, K17, K19, K20 | AsyncAPI | draft, [file](../contracts/k18-events.asyncapi.yaml) |
| `k18.unit.v1` (what a unit provides and needs, ADR-0043) | each service, in its `unit.json` | K18 package | JSON Schema | draft, [file](../contracts/k18-unit.schema.yaml) |
| `k18.installation.v1` (where the units of an installation answer) | whoever runs the units | K18 (`mycelvion-installer`) | JSON Schema | draft, [file](../contracts/k18-installation.schema.yaml) |
| `k18.readiness.v1` (report of the readiness check) | K18 (`mycelvion-installer`) | people of the operator, K18 | JSON Schema | draft, [file](../contracts/k18-readiness.schema.yaml) |
| `k18.unit-health.v1` (whether a unit can do its work, since when, and which components it waits for) | each unit, not K22 | K15, K18 (`mycelvion-installer`) | OpenAPI | draft, [file](../contracts/k18-unit-health.openapi.yaml) |
| `k18.operations.v1` (health, version, maintenance) | K18 | K14, K15 | OpenAPI | planned |
| `k18.secrets.v1` (credentials held by components, ADR-0038) | K18 | K01 (`k01-front`, voice adapters, administration view), K09 connector workers, K10, K11 adapters | OpenAPI | draft, [file](../contracts/k18-secrets.openapi.yaml) |
| `k18.features.v1` (operator feature switches, ADR-0028) | K18 | K01 (also administration), `k01-front`, `k01-voice`, K03, K04, K06, K09, K11, K20 | OpenAPI | draft, [file](../contracts/k18-features.openapi.yaml) |
| `k18.feature-catalogue.v1` (switchable features and hard limits) | K18 | K01 admin views, all enforcing components | YAML catalogue | draft, [file](../contracts/k18-feature-catalogue.yaml) |
| `k13.evidence.v1` | K13 | all (writers per `k13.event-types.v1`) | OpenAPI and gRPC | draft, [OpenAPI](../contracts/k13-evidence.openapi.yaml), [gRPC](../contracts/proto/mycelvion/k13/v1/evidence.proto) |
| `k13.events.v1` | K13 | K14, K15, K17, K18, K21 | AsyncAPI | draft, [file](../contracts/k13-events.asyncapi.yaml) |
| `k13.event-types.v1` | K13 | all writers | YAML catalogue | draft, [file](../contracts/k13-event-types.yaml), [part 2](../contracts/k13-event-types.operations.yaml), [versions of earlier releases](../contracts/k13-event-types.released.yaml) |
| `k02.access-token.v1` (OIDC provider, token exchange, token claims) | K02 | all | OIDC, OpenAPI, JSON Schema | draft, [endpoints](../contracts/k02-identity.openapi.yaml), [claims](../contracts/k02-access-token.schema.yaml) |
| `k02.identity.v1` (agents, delegations, task grants, task plans, standing orders, order keys, runtimes, facts, session-bound user assertions) | K02 | K01, K03, K04, K05, K06, K07, K09, K10, K11, K12, K14, K15, K16, K17, K19, K20; facts: K03, K10, K12, K16, K17; who answers for an agent: also K21; revocation list: all | OpenAPI | draft, [file](../contracts/k02-identity.openapi.yaml), [plans](../contracts/k02-identity.plans.yaml) |
| `k02.events.v1` | K02 | K01, K03, K06, K07, K09, K10, K11, K12, K14, K15, K17, K19, K20, K21 | AsyncAPI | draft, [file](../contracts/k02-events.asyncapi.yaml) |
| `k02.scim.v1` (SCIM 2.0: users, groups) | K02 | customer IDM, through the outer door of K01 | OpenAPI, RFC 7643, RFC 7644 | draft, [file](../contracts/k02-scim.openapi.yaml) |
| `k04.registry.v1` (entries, versions, admissions, check, skills, agent directory) | K04 | K01, K02, K03, K06, K07, K08, K10, K11, K12, K16, K20, K21 | OpenAPI | draft (minimal in stage 1), [file](../contracts/k04-registry.openapi.yaml) |
| `k04.events.v1` | K04 | K02, K03, K06, K07, K08, K09, K10, K11, K12, K15, K20, K21 | AsyncAPI | draft, [file](../contracts/k04-events.asyncapi.yaml) |
| `k04.manifest.v1` (what a version says about itself, per kind) | K04 | K06, K07, K08, K11, K12, K20 | JSON Schema | draft, [file](../contracts/k04-manifest.schema.yaml) |
| `k03.decision.v1` | K03 | K01, K04, K05, K07, K08, K09, K10, K11, K12, K13, K14, K15, K16, K17, K18, K19, K21 | OpenAPI and gRPC | draft, [OpenAPI](../contracts/k03-decision.openapi.yaml), [gRPC](../contracts/proto/mycelvion/k03/v1/decision.proto) |
| `k03.policy-schema.v1` | K03 | policy authors, K11 (action types) | Cedar schema | draft, [file](../contracts/k03-policy.cedarschema), policy sets in [`k03-policies/`](../contracts/k03-policies/) |
| `k03.catalogues.v1` (purposes, data classes) | K03 | all | YAML, served by the API | draft, [file](../contracts/k03-catalogues.yaml) |
| `k03.events.v1` | K03 | K01, K05, K09, K10, K11, K15, K17, K19 | AsyncAPI | draft, [file](../contracts/k03-events.asyncapi.yaml) |
| `k09.retrieval.v1` | K09 | K05, K06, K12, K17; K01 (search, citations, statements, sources and spaces; `k01-front`: contact lookup and redemption) | OpenAPI | draft, [file](../contracts/k09-retrieval.openapi.yaml) |
| `k09.availability.v1` (free/busy slots, address book, rooms) | K09 | K05, K06, K07 | OpenAPI | draft, [file](../contracts/k09-availability.openapi.yaml) |
| `k09.ingest.v1` | K09 | K09 connector workers | OpenAPI | draft, [file](../contracts/k09-ingest.openapi.yaml) |
| `k09.connector.v1` (implemented by each connector worker) | connector workers | K09 | OpenAPI | draft, [file](../contracts/k09-connector.openapi.yaml) |
| `k09.events.v1` | K09 | K05, K12, K15, K17, K21 | AsyncAPI | draft, [file](../contracts/k09-events.asyncapi.yaml) |
| `k10.model.v1` (generations, embeddings, rerankings, speech; catalogue, routing rules, quality results) | K10 | K05, K06, K08, K09, K12, K15, K16, K17; K01 (administration; `k01-voice`, speech only) | OpenAPI | draft, [file](../contracts/k10-model.openapi.yaml), [catalogue](../contracts/k10-model.catalogue.yaml) |
| `k10.provider.v1` (decided calls, inside K10) | K10 (`k10-adapter`) | K10 (`k10-gateway`) | OpenAPI | draft, [file](../contracts/k10-provider.openapi.yaml) |
| `k10.configuration.v1` (hosts of providers to which calls may go; languages and own patterns for masking) | operator | K10 | JSON Schema (YAML) | draft, [file](../contracts/k10-configuration.schema.yaml) |
| `k10.events.v1` | K10 | K05, K09, K14, K15, K16, K21 | AsyncAPI | draft, [file](../contracts/k10-events.asyncapi.yaml) |
| `k16.budget.v1` | K16 | K01, K06, K10, K11, K15, K17, K19 | OpenAPI | draft, [file](../contracts/k16-budget.openapi.yaml) |
| `k16.events.v1` | K16 | K01, K10, K11, K15, K21 | AsyncAPI | draft, [file](../contracts/k16-events.asyncapi.yaml) |
| `k14.halt.v1` | K14 | all crossings, K01, `k01-front`, `k01-voice`, K03, K05, K06, K07, K15, K18, K19, K20, K21 | OpenAPI | draft, [file](../contracts/k14-halt.openapi.yaml) |
| `k14.events.v1` | K14 | K02, K06, K15, K17, K19, K21 | AsyncAPI | draft, [file](../contracts/k14-events.asyncapi.yaml) |
| `k15.telemetry.v1` (names, senders and standard measurements in telemetry) | K15 | all | YAML catalogue; the telemetry itself is OTLP over HTTP | draft, [file](../contracts/k15-telemetry.yaml) |
| `k15.quality.v1` (quality runs, pilot targets) | K15 | K01, K17 (targets), K21 (runs) | OpenAPI | draft, [file](../contracts/k15-quality.openapi.yaml) |
| `k15.configuration.v1` (test sets) | operator | K15 | JSON Schema (YAML) | draft, [file](../contracts/k15-configuration.schema.yaml) |
| `k15.events.v1` | K15 | K14, K17, K21 | AsyncAPI | draft, [file](../contracts/k15-events.asyncapi.yaml) |
| `k17.privacy.v1` (data requests, legal holds, fact sheet, pilot mode) | K17 | K01, all holders of personal data, K18 (legal hold check) | OpenAPI | draft, [file](../contracts/k17-privacy.openapi.yaml), [legal holds](../contracts/k17-privacy.holds.yaml) |
| `k17.events.v1` | K17 | K01, all holders of personal data, K18, K21 | AsyncAPI | draft, [file](../contracts/k17-events.asyncapi.yaml) |
| `k17.holders.v1` (holders of personal data and how they erase) | K17; each holder adds its entry | all | YAML catalogue | draft, [file](../contracts/k17-holders.yaml) |
| `k05.assistant.v1` | K05 | K01, K06, K07 (agents, assistant steps), K15 (questions of test people, how an instance is), K17 (conversations of an access request) | OpenAPI | draft, [file](../contracts/k05-assistant.openapi.yaml) |
| `k05.events.v1` | K05 | K15, K21 | AsyncAPI | draft, [file](../contracts/k05-events.asyncapi.yaml) |
| `k01.api.v1` (public REST API, inbound agent requests) | K01 | web application, people's clients, K06 (requests with a `disclose` step) | OpenAPI | draft, [file](../contracts/k01-api.openapi.yaml), [self-service](../contracts/k01-api.self-service.yaml), [agents](../contracts/k01-api.agents.yaml) |
| `k01.internal.v1` (messages to people, data requests) | K01 | K07 (messages of workflows), K17 (what K01 has about the person of an access request) | OpenAPI | draft, [file](../contracts/k01-internal.openapi.yaml) |
| `k01.web.v1` (files, sign-in and session of the web application) | K01 | web application | OpenAPI | draft, [file](../contracts/k01-web.openapi.yaml) |
| `k01.mcp-tools.v1` (MCP server tools) | K01 | people's MCP clients; external agents only through `request` (ADR-0022) | MCP 2025-11-25, JSON Schema | draft, [file](../contracts/k01-mcp-tools.json) |
| `k01.external.v1` | K01 (`k01-front`) | Website widget, external agents, registered partners | OpenAPI | draft (stage 3), [file](../contracts/k01-external.openapi.yaml) |
| `k01.verification.v1` (E1 verification methods and credential bindings, ADR-0031) | K01 (`k01-front`) | Website widget, external agents | OpenAPI | draft (stage 3), [file](../contracts/k01-verification.openapi.yaml) |
| `k01.app-confirm.v1` (implemented by the operator's customer app backend) | Operator | K01 (`k01-front`) | OpenAPI | draft (stage 3), [file](../contracts/k01-app-confirm.openapi.yaml) |
| `k01.voice.v1` (voice adapter protocol, one WebSocket per call) | K01 (`k01-voice`) | Voice adapters, one per telephony provider family (`k01-voices`) | AsyncAPI | draft (stage 4), [file](../contracts/k01-voice.asyncapi.yaml) |
| `k01.voice-lines.v1` (voice line administration) | K01 (`k01-voice`) | K01, only its unit for the organisation's people (administration views) | OpenAPI | draft (stage 4), [file](../contracts/k01-voice-lines.openapi.yaml) |
| `k01.events.v1` (`k01.handover` to the K07 hook intake) | K01 | K07 | AsyncAPI | draft (stage 3), [file](../contracts/k01-events.asyncapi.yaml) |
| `k12.experience.v1` (run records, feedback, recall, personal memory, reports, data requests) | K12 | K01, K05, K06, K09, K10, K11, K17 | OpenAPI | draft, [file](../contracts/k12-experience.openapi.yaml) |
| `k12.events.v1` | K12 | K04, K05, K09, K15, K21 | AsyncAPI | draft, [file](../contracts/k12-events.asyncapi.yaml) |
| `k06.runtime.v1` | K06 | K01 (`k01-front` and `k01-voice` for conversations with front agents), K07, K08, K15 | OpenAPI | draft (stage 2), [file](../contracts/k06-runtime.openapi.yaml) |
| `k06.session.v1` (the only way of an agent in its sandbox to the platform) | K06 (`k06-proxy`) | K06 (agent program) | OpenAPI | draft (stage 2), [file](../contracts/k06-session.openapi.yaml) |
| `k06.events.v1` | K06 | K01, K07, K12, K15, K21 | AsyncAPI | draft (stage 2), [file](../contracts/k06-events.asyncapi.yaml) |
| `k07.workflow.v1` | K07 | K01, K08; hooks: apps, `k01-front` (hand-over) | OpenAPI | draft (stage 2), [file](../contracts/k07-workflow.openapi.yaml) |
| `k07.definition.v1` | K07 | K04, K07, K08 | JSON Schema | draft (stage 2), [file](../contracts/k07-definition.schema.yaml) |
| `k07.events.v1` | K07 | K01, K06, K12, K15, K21 | AsyncAPI | draft (stage 2), [file](../contracts/k07-events.asyncapi.yaml) |
| `k08.builder.v1` | K08 | K01, K04, K06 | OpenAPI | draft (stage 2), [file](../contracts/k08-builder.openapi.yaml) |
| `k08.test-case.v1` | K08 | K06, K08 | JSON Schema | draft (stage 2), [file](../contracts/k08-test-case.schema.yaml) |
| `k08.events.v1` | K08 | K04, K15, K21 | AsyncAPI | draft (stage 2), [file](../contracts/k08-events.asyncapi.yaml) |
| `k19.action-token.v1` (from `capability.v1`) | K19 | K11, K14, K20 | OpenAPI | draft (stage 2), [file](../contracts/k19-action-token.openapi.yaml) |
| `k19.action-token-claims.v1` | K19 | K11, K20, targets | JSON Schema | draft (stage 2), [file](../contracts/k19-action-token.schema.yaml) |
| `k19.events.v1` | K19 | K11, K15, K20, K21 | AsyncAPI | draft (stage 2), [file](../contracts/k19-events.asyncapi.yaml) |
| `k11.action.v1` | K11 | K01, K02, K06, K07, K08, K12, K20, K21 | OpenAPI | draft (stage 2), [file](../contracts/k11-action.openapi.yaml) |
| `k11.action-types.v1` | K11 | K03 (Cedar actions), K06, K16, K20 | YAML catalogue | draft (stage 2), [file](../contracts/k11-action-types.yaml) |
| `k11.parameter-corpus.v1` (test cases of the normal form) | K11 | K20 | YAML catalogue | draft (stage 2), [file](../contracts/k11-parameter-corpus.yaml) |
| `k11.detector-corpus.v1` (test cases of the detectors) | K11 | K20 | YAML catalogue | draft (stage 2), [file](../contracts/k11-detector-corpus.yaml) |
| `k11.rule-corpus.v1` (test cases of the language of rules) | K11 | K20 | YAML catalogue | draft (stage 2), [file](../contracts/k11-rule-corpus.yaml) |
| `k11.action-package.v1` | K11 | K03, K04, K08, K20 | JSON Schema (YAML) | draft (stage 2), [file](../contracts/k11-action-package.schema.yaml) |
| `k11.rulebook.v1` | K11 | K01, K08, K20 | JSON Schema (YAML) | draft (stage 2), [file](../contracts/k11-rulebook.schema.yaml) |
| `k11.decision.v1` | K11 | K19 | JSON Schema (JWS payload) | draft (stage 2), [file](../contracts/k11-decision.schema.yaml) |
| `k11.tool.v1` (decided actions, inside K11) | K11 (`k11-adapter-<protocol>`) | K11 (`k11-action`) | OpenAPI | draft (stage 2), [file](../contracts/k11-tool.openapi.yaml) |
| `k11.configuration.v1` (tools, targets and domains of an installation) | Operator | K11 | JSON Schema | draft (stage 2), [file](../contracts/k11-configuration.schema.yaml) |
| `k11.receipt.v1` | K11 | K20, K21, targets | JSON Schema (JWS payload) | draft (stage 2), [file](../contracts/k11-receipt.schema.yaml) |
| `k11.events.v1` | K11 | K01, K06, K12, K15, K21 | AsyncAPI | draft (stage 2), [file](../contracts/k11-events.asyncapi.yaml) |
| `k20.guardian.v1` (check of typed actions, detection profile, probes) | K20 | K04, K07, K11, K15, K17, K21 | OpenAPI | draft (stage 2), [file](../contracts/k20-guardian.openapi.yaml) |
| `k20.stop.v1` (what a sender gets when nothing was forwarded or no answer came back) | K20 | K01, K11 | JSON Schema (problem body) | draft (stage 2), [file](../contracts/k20-stop.schema.yaml) |
| `k20.routes.v1` (which requests a guardian takes for its tool) | K20 | K11 | JSON Schema | draft (stage 2), [file](../contracts/k20-routes.schema.yaml) |
| `k20.configuration.v1` (tool, targets, routes and limits of one guardian) | Operator | K20 | JSON Schema | draft (stage 2), [file](../contracts/k20-configuration.schema.yaml) |
| `k20.events.v1` | K20 | K11, K21 | AsyncAPI | draft (stage 2), [file](../contracts/k20-events.asyncapi.yaml) |
| `k21.incidents.v1` (incidents, reports of people, rules, obligations) | K21 | K01, K08, K17 | OpenAPI | draft (stage 2), [file](../contracts/k21-incidents.openapi.yaml) |
| `k21.report.v1` | K21 | K01, K04, K08, K11, K14, K15, K20 | AsyncAPI | draft (stage 2), [file](../contracts/k21-report.asyncapi.yaml) |
| `k21.configuration.v1` | operator | K21 | JSON Schema (YAML) | draft (stage 2), [file](../contracts/k21-configuration.schema.yaml) |

Every LLD change that touches an interface updates this catalogue. `k18.operations.v1` is still planned; it follows with the K18 operations runbook.
