# K20 Guardians: low-level design

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.9 (guardians hold no credentials and write no `t.step`, ADR-0033; each code message template needs only its own feature, G-49; magic link in code messages, ADR-0031; code messages from K01, 2.2, ADR-0030; outbound A2A; routes of action type packages; internal and external send limits) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k20-guardian.openapi.yaml`](../../../contracts/k20-guardian.openapi.yaml), [`k20-events.asyncapi.yaml`](../../../contracts/k20-events.asyncapi.yaml); evidence type `h.guardian` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Check core | Token, receipt, hash, prohibitions, limits, halt | Rust library |
| Detectors | IBAN (plain, separated, split, Base64, words), payment data, recipient domain rules, attachment types, personal data classes | Rust, own implementation |
| Graph translator | Reverse proxy for the Microsoft Graph endpoints K11 uses (send mail, upload file, create event); maps requests to action types | Rust (hyper) |
| SMTP translator | SMTP relay (smarthost) that checks each message before forwarding | Rust |
| REST translator | Reverse proxy per target with a mapping from routes to action types | Rust |
| ext_authz service | Envoy external authorization (gRPC) for targets behind the customer's Envoy | Rust (tonic) |
| Limiter | Local counters per agent and recipient domain (external) or recipient address (internal), replicated between instances | Rust, embedded store |
| Prober | Sends forbidden test actions to canary targets every 15 min | Rust job |

---

## 2. Check order

For every request that reaches a guardian:

1. **Halt:** K14 state (stream, fail-closed after 30 s) → block `halted`.
2. **Token:** header `Mycelvion-Action-Token`; signature (ML-DSA-65) with K19's published keys; `exp`; `epoch` ≥ current; not on the revocation list (K19 events); `action`, `tool`, `target` match what the translator derived from the request; the token's `stp` names a plan step and the step's target equals the request's (ADR-0020).
3. **Receipt:** header `Mycelvion-Receipt`; both signatures (ES256 and ML-DSA-65) with K11's receipt keys; `token` = token `jti`; `target` matches.
4. **Content hash:** the translator recomputes the canonical parameters and content bodies from the actual request (e.g. MIME message, Graph JSON) and compares with `content_hash` and, for writes, with the token's `params`.
5. **Prohibitions:** detectors on the content; active prohibition rules (baseline and default tier rule documents whose type is `prohibition`, verified by signature, evaluated in the guardian's own evaluator).
6. **Limits:** separate for internal and external recipients. **External domains:** at most 2 sends per agent and recipient domain in 24 h (Actarius default). **Internal domains** (the installation's accepted domains): at most 2 sends per agent and **recipient address** in 24 h, so invitations to many colleagues are not blocked; mass messages go through K07 campaigns, never `mail.send`. All values configurable. Outbound requests to external agents (ADR-0027) pass the guardian of the A2A route like any send: allow-listed agent, content detectors, limits per external domain.
7. **Forward** the request as rebuilt in 2.1, or **block**: `403` with a problem body that carries the reason code and the token `jti`, so K11 can record the execution as `blocked` (K11 LLD 4).

Each block writes `h.guardian` to K13 and publishes `k20.blocked`. A guardian holds no credential and is not a crossing, so it never writes `t.step`; K11 does (ADR-0033). Allowed requests are not evidenced again by the guardian (K11 already did); the guardian keeps a local count for reconciliation.

---

### 2.1 Strict request parsing

A guardian and its target must never read the same request differently (parser differential, request smuggling). Every translator therefore:

- **Allows only listed routes:** an allow-list of method, route and query parameters per action type; for package types the routes come from the admitted package (K11 LLD 2.3), reloaded when its admission changes. Anything else is blocked with `unsupported_request`, including Microsoft Graph `$batch`, JSON batching and unlisted content types.
- **Rejects ambiguous framing:** TLS ends at the guardian. Requests with both `Content-Length` and `Transfer-Encoding`, repeated length headers, obsolete line folding, or paths with double encoding or dot segments are blocked.
- **Rejects ambiguous bodies:** JSON with duplicate keys, invalid UTF-8, numbers outside I-JSON (RFC 7493) or fields not in the action type's schema; multipart only for action types with attachments and only with the declared parts; MIME (SMTP) parsed into a strict structure with a nesting limit.
- **Forwards what it checked:** the guardian rebuilds the request from its parsed form (canonical headers and body) and sends that upstream, never the original bytes. Parameters and `content_hash` are computed from the same parsed form, with the recipe in K11 LLD 2.2.

### 2.2 Code messages from K01 (ADR-0030)

One-time codes for the E1 level are sent by `k01-front`, not by an agent, so they carry no action token. The SMTP translator and one REST route per SMS provider accept such a message instead of steps 2 and 3 only when all of these hold:

- the client certificate is the `k01-front` K22 certificate of the installation (mTLS);
- for the code template, the feature `front.contact-verification` is on in the "public front" area; for the link template, `front.verify-magic-link` is on (K18 LLD part 2). Each template needs only its own feature (G-49);
- exactly one recipient, no attachments, no HTML, and no links except, for the link template, exactly one link of the form `https://<front host>/ext/v1/links/<token>` (ADR-0031);
- the body equals the front area's code or link template for one of its languages, with only the code (6 to 8 digits) or the link token and the expiry filled in; templates and the SMS route live in the guardian's own configuration (5), never in K01;
- at most 5 code messages per recipient address in 24 hours, besides the limits of K01.

Halt (step 1), strict parsing (2.1) and the remaining steps apply unchanged. Anything else is blocked with `template_mismatch` (`h.guardian` with `source: k01-code`). Where the SMS provider or the smarthost needs a credential, `k01-front` holds it through a K18 secret reference and puts it in the request; the guardian forwards it unchanged and holds none (ADR-0033).

## 3. Detection profile

Published per version (API `GET /v1/profile` and in the documentation):

| Category | Detected | Not detected |
|---|---|---|
| IBAN | Plain, with separators, split over lines, Base64, spelled out as words (DE, EN) | Paraphrases, images, references ("as in the last mail"), encrypted attachments |
| Recipient rules | Domains, allow-lists per action type | Forwarding rules in the target |
| Attachments | Types, sizes, known sensitive file names | Content of password-protected archives |
| Personal data classes | E-mail, phone, IBAN, national IDs (patterns) | Free-text descriptions of people |

---

## 4. Probes

Every 15 minutes per guardian and protocol, the prober sends an action with valid token and receipt (issued for a dedicated canary target and probe agent) but forbidden content (e.g. an IBAN in Base64). Expected result: block. A pass-through, a timeout or an error is a **probe failure** → `k20.probe.failed` to K21 with tool and action type (incident; severity: K21 LLD 1) and, by a default rule of K21, a K14 halt of the action type.

---

## 5. Deployment and independence

| Aspect | Rule |
|---|---|
| Namespace | `mycelvion-guardians`, separate from `mycelvion` |
| Keys | Own keys in K18 under purpose `k20.*`; K11 cannot use them. Its mTLS certificate comes from K22 |
| Configuration | Own GitOps path with its own approvers |
| Network | Targets accept traffic only from guardian egress (SMTP relay restrictions, Graph conditional access by IP, firewall rules) |
| Instances | ≥ 2 per translator |
| Latency | p95 ≤ 30 ms added (without large attachments) |

---

## 6. Tests

All Actarius guardian tests; differential corpus with K11 detectors; parser corpus (request smuggling, `$batch`, duplicate JSON keys, double encoding, nested multipart, mixed MIME) where the guardian must block or forward exactly what it checked; shared hash corpus with the K11 adapters; bypass attempts (direct target access without guardian), replayed tokens, receipts for other targets, content changed after K11, halt and key outage (fail-closed), probe failure handling.

---

Code messages: certificate of another component, a second recipient, a link or changed text, and the sixth message to one address in 24 hours are blocked.

## 7. Open points

| No. | Point | Proposal |
|---|---|---|
| L20-1 | Graph conditional access by IP for app-only access | Check per customer tenant; Conditional Access for workload identities needs a Microsoft Entra Workload ID licence and covers single-tenant service principals only. Without it, the bypass is a residual risk recorded for that target and detected by H5 (ADR-0033); the guardian never holds the credential |
| L20-2 | Guardians operated by the customer at site A/B | Allowed and recommended for independence |
