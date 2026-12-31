# K01 Access: low-level design, part 2: outward-facing agents and external agents

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.9 (the unit `k01-front` and whom it calls, 2.1; `k01-front` holds the code message credential, ADR-0033; run 07 gaps G-49 to G-52; verification methods 3.1, deviations 9, ADR-0031; code delivery 3, ADR-0030; hand-over as a K01 function and voice in part 3, ADR-0029; operator feature switches, ADR-0028; requester claim `req`, outbound contracts, duplicates and concurrency; run 02 gaps G-41 to G-44) |
| **Part 1, part 3** | [lld.md](lld.md), [lld-voice.md](lld-voice.md) (phone agent) |
| **Decisions** | [ADR-0027](../../decisions/ADR-0027.md) (outward-facing agents), [ADR-0025](../../decisions/ADR-0025.md) (service accounts), [ADR-0023](../../decisions/ADR-0023.md) (disclosure about the requester), [ADR-0022](../../decisions/ADR-0022.md) (inbound requests) |
| **Contracts** | [`k01-external.openapi.yaml`](../../../contracts/k01-external.openapi.yaml), [`k01-verification.openapi.yaml`](../../../contracts/k01-verification.openapi.yaml), [`k01-app-confirm.openapi.yaml`](../../../contracts/k01-app-confirm.openapi.yaml) (implemented by the operator); `ExternalParty`, `RegisteredPartner*` in [`k02-identity.schemas.yaml`](../../../contracts/k02-identity.schemas.yaml); evidence `k01.external`, `k02.partner` |

---

## 1. Principles

- External parties **ask**; they never act inside the platform and never get tokens of it.
- **No customer accounts and no login.** K01 only establishes, per conversation, how sure it is who is asking (identity level), and binds a **customer reference** from the company's own systems.
- Front agents are **organisational agents** (ADR-0025) whose service account has `external: true` and lives in the area "public front" (S4). Their rights come from that account and its inbound order, never from the conversation.
- Everything from outside is **untrusted input**: front sessions start with `untrusted_input` on (K06 LLD 4).
- Every answer to a person carries the **AI notice** (EU AI Act Art. 50(1)). This is a hard limit and has no switch.
- **Operator feature switches** (ADR-0028, K18 LLD part 2): the external entry as a whole (`front.agents`), E1 codes (`front.contact-verification`), bookings (`front.consumer-booking`), voice (`front.voice`) and call recording (`front.call-recording`) are switchable features, off in a new installation. A channel or step whose feature is off answers "not offered" (503 for the whole entry); the front agent then hands over to a person where it can.

## 2. Channels (S1)

| Channel | Stage | Entry |
|---|---|---|
| Web chat | 3 | Widget on the company website; `POST /ext/v1/{front}/conversations` with `channel: web-chat`; one conversation per browser session |
| Mail and form intake | 3 | Support mailbox read through K09 (source `trust: external`) or form posts with `channel: form`; each message is one conversation |
| Agent endpoint | 3 | A2A and MCP per front agent, described by its card at `/.well-known/agent-cards/{front}.json`; plain HTTPS API of `k01.external.v1` |
| Registered partners | 3 | Agent endpoint with partner mTLS or `private_key_jwt` (S5) |
| Voice | 4 | A connected telephony provider forwards calls through a voice adapter (`k01.voice.v1`); speech goes through K10; `channel: voice`; Mycelvion does not run telephony ([part 3](lld-voice.md), ADR-0029) |

The external entry runs as its own deployment (`k01-front`) on its own host name, separate from the employee entry; it never accepts employee tokens.

### 2.1 The unit

- **Doors.** The outer door (`customers` in its `unit.json`) has the contracts `k01.external.v1` and `k01.verification.v1`. At the inner door there is only the health of the unit: no component calls it.
- **Nothing offered.** While `front.agents` is off in the area of the front agents, or its state is unknown, every call gets `k01.unavailable.not_offered` (503). Nobody gets a run then, so strangers cannot fill the evidence chain.
- **No token of an employee.** A call with an access token or a DPoP proof is refused (`k01.forbidden.identity`), whoever it belongs to. The token is not read and gets into no log. The only `Authorization` that the unit will ever take is the signed proof of a registered partner (3, E2); as long as nothing checks that, it is refused as well.
- **Own rights.** No list that names `k01` means this unit. A contract that it may use names `k01-front` (interface catalogue, 6), so an operation for the organisation's people cannot be reached from here even if the unit is taken over.
- **Errors** leave in the form of part 4, 4: class, code and what the caller can do, never the origin.

Whom it calls, always with its own certificate and, for everything somebody outside asks for, with the purpose `customer-service`:

| Component | Operation | What for |
|---|---|---|
| K06 | `startSession`, `sendMessage`, `getSession`, `streamSteps`, `stopSession` | The conversation with the front agent (4) |
| K07 | `receiveHook` | Hand-over to a person (4, step 6) |
| K09 | `lookupContact`, `redeemContact`, `lookupCredentials` | Verification (3) |
| K02 | none in the contract yet | The external party of a conversation (3) |
| K16 | none in the contract yet | Cost caps of a conversation and a day (6) |
| K18 | `getFeatureState`; `readSecretValue`; keys of `k01.data` | What the operator offers; credential for sending the code; bindings |
| K13, K14 | as every unit | Evidence, halts |
| Operator's app, K20 | `k01.app-confirm.v1`; translators for mail and SMS | Verification (3.1), code message (3) |

The unit is built as a hull (ADR-0043): what it offers answers `k01.unavailable.not_built`, with an entry in the evidence chain.

## 3. Identity levels

| Level | How | What it allows |
|---|---|---|
| **E0** unknown | Nothing, or a request signature (RFC 9421) with a key published under the agent's domain, which gives a verified **domain** for limits and abuse handling only | Public information; the low-risk actions of the front agent's inbound order (ticket, consultation booking, callback, S3) |
| **E1** verified for a reference | The requester names a customer reference and proves it with one of the methods of 3.1 that the operator offers: a one-time code or magic link to the **contact on file** (CRM or ERP, K09 LLD 3.6), a passkey, an app confirmation or an agent key | Records of that reference only (`disclose:<kind>/requester`, ADR-0023); low-risk self-service on it, confirmed to the contact on file |
| **E2** registered partner | Partner key registered by the company with four eyes (K02 `RegisteredPartner`), presented by mTLS or `private_key_jwt` | Records of the partner's reference within the agreed scope; the actions named in the partner agreement within limits |

**One-time code (S2).** 6 to 8 digits, valid 10 minutes, single use, bound to the conversation and reference. The response to "send a code" is the same whether the reference exists or not. After 5 wrong codes the reference path is locked for 1 hour for that conversation, domain and reference (`k01.external` `locked`). Caller ID or a domain signature never raises the level.

**Code delivery (ADR-0030).** Sending the code is a K01 function of the verification dialogue, not an agent action: the agent only signals `verification_needed` and never sees the code. `k01-front` generates the code (CSPRNG) and keeps only a keyed hash of it with the conversation; it redeems the K09 handle once (`redeemContact`) and holds the address in memory for this one message. E-mail goes through the K20 SMTP translator to the operator's smarthost, SMS through a K20 REST route to the operator's SMS provider; where the smarthost or the SMS provider needs a credential, `k01-front` holds it through a K18 secret reference and the guardian forwards it unchanged (ADR-0033). The message is the front area's fixed code template per language, with only the digits and the expiry filled in; K20 blocks anything else (K20 LLD 2.2). `k01.external` records `code_sent` or `code_failed`, never the address or the code.

K01 creates an `ExternalParty` (pseudonym `x-…`, channel, level, reference, domain, partner) in K02 for the conversation only; it expires with the conversation (default 24 h idle). When the front agent's session exchanges tokens, K02 writes the pseudonym into the claim `req` of the access token and of every step token; K03 loads the party's facts from K02 and puts them into `context.requester` (K03 LLD 2). A level change (E0 to E1) is a new fact version; K03 facts are invalidated like any K02 change (≤ 10 s), so the next decision sees the new level and reference.

### 3.1 Verification methods (ADR-0031)

Besides the code, the operator may offer further methods per front agent and channel (`k01.verification.v1`). Each ends in the same level E1 for the bound reference, each is a switchable feature, and `listMethods` returns only those that are on and configured. `ExternalParty.method` and `k01.external` record which one was used.

| Method | Channel | How it works |
|---|---|---|
| `code` | web, voice | As above (ADR-0030) |
| `magic-link` | web | `requestLink` with the reference and the widget's window nonce; a single-use link to `/ext/v1/links/{link}` on the front host goes to the contact on file through K20 like the code, valid 10 minutes. Opening the link changes nothing; `confirmLink` with the same window nonce raises that conversation only |
| `passkey` | web | WebAuthn with the front host as relying party and discoverable credentials; the reference comes from the binding, never from the request. K01 finds the binding by the assertion's credential id: in the platform store directly, in the CRM store through K09 `lookupCredentials` with `credential_id`, which returns the bound reference (G-50). The user handle is a random id per binding, never the reference. Enrolled with `enrolCredential` in a conversation already at E1 |
| `app` | web, voice | K01 calls the operator's app backend (`k01.app-confirm.v1`) with three two-digit numbers and tells the requester one of them; E1 only when the app reports `confirmed` with that number within 2 minutes. Same answer whether or not the reference uses the app |
| `agent-key` | agent | `agentKeyChallenge` gives a nonce (60 s) bound to conversation and reference; the agent returns a compact JWS over nonce, conversation and reference with a key bound to the reference. Bound by the customer at E1 in a web conversation (`enrolCredential`) or by domain: the CRM keeps the customer's domain and K01 fetches `https://<domain>/.well-known/mycelvion-agent-keys.json` through the egress proxy (cached 1 hour). The proxy allows these fetches through a separate rule: only domains that K09 `lookupCredentials` returned for the reference in this conversation, HTTPS on port 443, GET of exactly that path, no redirects, at most 64 KiB, 5 s timeout; never a host from the requester (K18 LLD 6.3, G-51) |

**Credential bindings.** One entry per credential: reference, type, public key, name, created, expires (at most 12 months), enrolled-by method, state; at most 5 active per reference. Per front area the operator chooses the store: `platform` (table in `k01-front`, encrypted with `k01.data`) or `crm` (a field the operator maintains; K09 `lookupCredentials`; `enrolCredential` then answers 403 and the operator enrols in its CRM). Bindings end at expiry, by `revokeCredential` at E1, by the operator, and in the platform store when K09 reports a changed `contact_hash` for the reference. A binding is not an account: no password, no profile, nothing beyond the conversation. Caller ID, a sender domain alone or a browser fingerprint never raise the level.

## 4. From a message to an answer

1. K01 checks limits (per channel, domain, partner, reference; K16 cost caps) and records `k01.external`.
2. K01 hands the message to the front agent as an inbound request (ADR-0022) with mandate `agent_request`; the session runs under the front agent's service account, with the external party as requester and the agent's inbound order deciding which actions are allowed at which level.
3. K03 baseline applies the level: E0 reads and discloses only `public` data, E1 and E2 only records whose `reference` equals the bound one, and no one below E2 changes, deletes or pays (`baseline.external.*`).
4. Answers leave through the `disclose` step (ADR-0022) with the AI notice. The session's `signals` (`k06.runtime.v1`) tell K01 that the question needs E1 (`verification_needed`, shown to the requester as the verification step) or that a person should take over (`handover`); K01 never passes the signals on.
5. **Bookings at E0** (S3) are tentative until the contact the requester gave confirms them (double opt-in); unconfirmed bookings expire after 24 h.
6. **Hand-over** (ADR-0029, 7): anything the front agent may not do (contract changes, cancellations, payments, complaints), a requester asking for a person, a lockout, a halt or a feature switched off hands the conversation to a person. Hand-over is a **K01 function, not an agent action**: K01 ends the front session and posts the event `k01.handover` (`k01.events.v1`) to the K07 hook intake (mTLS, its K22 certificate). The event starts the front agent's admitted hand-over workflow, which has only person tasks for the account's users and therefore acts for nobody (K07 LLD 3.2). Fields: conversation, channel, front, level, bound reference, reason, the agent's note (marked untrusted), contact for the answer if the requester gave one. The requester is told that a person will answer. Because no agent acts, the rule of two of the front session (untrusted input and sensitive data after an E1 read) cannot block a hand-over. Hooks are queued for 15 minutes if K07 is unreachable.

## 5. Outbound to external agents

An internal agent asks an external agent (UC-EXT-07) only with an `agent_request` step whose target `k01:external/<entry>` is on the area's **external agent allow-list** (K04 LLD 3.3, `/v1/areas/{area}/external-agents`; K03 entity `ExternalAgent`, `default.agent.request-external`), sent through MCP `request` with `agent: ext:<entry>` and recorded as `k01.outbound`, through a `disclose` step for what leaves. K01 signs the request with the installation's agent identity (certificate from K22, RFC 9421 signature), sends it, and returns the answer to the asking session as **untrusted input**. K01 refuses a `disclose` step whose data class is above the entry's `disclose_max`. K20 checks what leaves like any outbound content.

## 6. Abuse protection (G-40)

Per channel and front agent: request rate per IP prefix, per verified domain and per partner; concurrent conversations per front agent (default 200) and per IP prefix (default 5); duplicate detection per sender (same contact or domain and the same message hash within 24 h is attached to the existing ticket, not a new one); cost cap per conversation and per day (K16); message size limits; code request and failure limits (3); prompt injection treated as content (rule of two, no tools beyond the inbound order). K21 signals: spikes per domain, repeated lockouts, cost cap reached. K14 can stop one front agent or the whole front area.

## 7. Data protection

Conversations, transcripts and recordings are personal data of the external party: purpose `customer-service`, retention 90 days by default (configurable shorter; call audio 30 days, kept only with consent, part 3, 6.2), holder row in K17 LLD 2. Codes are sent under the contract or legitimate interest of the company; the contact address is resolved only for sending and kept nowhere (ADR-0030). Whether codes, call recording and agent bookings may be used in its jurisdictions is the operator's decision: each is a switchable feature whose catalogue entry names the legal points to consider (Art. 50, information duties, legal basis for codes, call recording consent, consumer protection for agent bookings); they are operator information, not a go-live condition (ADR-0028).

## 8. Tests

Verification methods: a scanner opening a magic link changes nothing; a link confirmed from another window is refused; a passkey of a revoked or expired binding is refused; a passkey never binds a reference named in the request; an app confirmation with the wrong number is refused; an agent-key JWS for another conversation or an old nonce is refused; a changed contact on file revokes platform bindings; with each method's feature off it answers 503; every method gives the same answers for unknown references.


E0 sees no order; E1 sees only the bound reference; the code never appears in the session, K10, K11 or the evidence; a code message with any text besides the template is blocked by K20; a handle cannot be redeemed twice; wrong code five times locks; same answer for unknown and known references; partner key of another partner refused; booking without confirmation expires; hand-over for a cancellation, also after an E1 read (no agent action, hook to K07); signals never reach the requester; outbound request to an agent not on the allow-list refused; answer from an external agent sets `untrusted_input`; each front feature switched off refuses its channel or step within 60 seconds.

## 9. Deviations

| Exception | Why | Metric | Review |
|---|---|---|---|
| `k01.passkey`: passkeys use classical signatures (ES256, EdDSA) | WebAuthn in browsers offers no post-quantum algorithm yet (guideline 7, ADR-0031) | `mycelvion.k01.passkey.assertions` by algorithm | When a major browser supports ML-DSA in WebAuthn; at the latest 15 Dec 2027 |
| Agent keys may be Ed25519 or P-256 | External parties without ML-DSA (ADR-0018: preferred externally, classical fallback) | `mycelvion.k01.agent_key.proofs` by algorithm | Yearly |

## 10. Open points

| No. | Point | Proposal |
|---|---|---|
| L01-E1 | `k02.identity.v1` has `ExternalParty`, but no operation that creates one or raises its level | An operation of K02 for `k01-front` alone, with its certificate |
| L01-E2 | `lookupContact`, `redeemContact` and `lookupCredentials` ask for an access token; a caller from outside has none, and the unit has none of a person | Decide with K09: the certificate of `k01-front`, or the token of the front agent's service account |
| L01-E3 | `k16.budget.v1` has no operation for the caps of a conversation | With the limits (6) |
| L01-E4 | The key purpose `k01.data` is that of the unit for the organisation's people as well. K18 opens what is sealed with it during a halt too, because people need their sessions to end one (K18 LLD 4.3). With this purpose `k01-front` could open its bindings during a halt as well | A key purpose of its own before the unit keeps its first binding |
| L01-E5 | Which websites may contain the widget (CORS) | A setting per front agent, with the web chat |
