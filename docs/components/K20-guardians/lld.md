# K20 Guardians: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k20-guardian.openapi.yaml`](../../../contracts/k20-guardian.openapi.yaml), [`k20-stop.schema.yaml`](../../../contracts/k20-stop.schema.yaml), [`k20-routes.schema.yaml`](../../../contracts/k20-routes.schema.yaml), [`k20-configuration.schema.yaml`](../../../contracts/k20-configuration.schema.yaml), [`k20-events.asyncapi.yaml`](../../../contracts/k20-events.asyncapi.yaml), [`k20-errors.yaml`](../../../contracts/k20-errors.yaml), [`k11-detector-corpus.yaml`](../../../contracts/k11-detector-corpus.yaml), [`k11-rule-corpus.yaml`](../../../contracts/k11-rule-corpus.yaml); evidence type `h.guardian` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Check core | Token, receipt, hash, prohibitions, limits, halt | Rust library |
| Detectors | IBAN (plain, separated, split, Base64, words), payment data, recipient domain rules, attachment types, personal data classes | Rust, own implementation |
| Graph translator | Reverse proxy for the Microsoft Graph endpoints K11 uses (send mail, upload file, create event); maps requests to action types | Rust (hyper) |
| SMTP translator | SMTP relay (smarthost) that checks each message before forwarding | Rust |
| REST translator | Reverse proxy before one tool with a mapping from routes to action types | Rust (hyper) |
| ext_authz service | Envoy external authorization (gRPC) for targets behind the customer's Envoy | Rust (tonic) |
| Memory | Which tokens were used here (2.5); what each agent has sent to each recipient domain (external) or recipient address (internal) in 24 h | Rust, PostgreSQL of its own |
| Prober | Sends forbidden test actions to canary targets every 15 min | Rust job |

A guardian stands before exactly one tool and has one translator (K20-D5). They all are the same unit, `k20-guardian`, with different configurations (5.1). Its certificate carries the name `k20`. Later, when an installation can have several (5.1), it will be `k20-<name>`.

---

## 2. Check order

Requests to the tool come on a listener of their own (default port 8444), because their paths belong to the tool and could be those of the guardian's own contract. The description of the unit names this port and the `senders` of the configuration (5.1), so that the installation opens this way for them and for nobody else (K18 LLD part 4, 6.3). The guardian reads requests only from the units its configuration names, by their certificate; anybody else gets `k20.forbidden.edge`. It works on at most 64 requests at a time; one more gets `k20.unavailable.overloaded`, and nothing took place. When the sender leaves, a request goes on to its end, because it could be between the mark on the token and the answer of the tool. Then the translator reads the request (2.1) and derives action type, target, parameters and content from it. For every request:

1. **Halt:** K14 state (stream, fail-closed after 30 s). It is looked at when the request comes, and twice when the connection to the target is open, with everything the token names (area, agent, run, tool, action type, token and signing key): right before the token is marked as used, and once more right after that, directly before the request goes out, because the database may have let it wait. The end of the token and the remaining time are checked at the same two places. A request that is stopped at the last one is not sent; its token is used up, and it has counted for the limits.
2. **Token:** header `Mycelvion-Action-Token`; signature (ML-DSA-65) with K19's published keys; `iat` and `exp`, with the 30 seconds that two clocks may be apart (K02 LLD 4.3); `action`, `tool`, `target` and `area` match what the translator derived from the request and what the configuration says about the target; the token's `stp` names a plan step and the step's target equals the request's (ADR-0020). Then the guardian asks K19 for the state of the token (`getTokenState`): it has to be `consumed` and of the current epoch. K11 consumes a token immediately before it sends, so one that is still open comes from somebody who goes around K11, and a revoked one was never consumed.
3. **Receipt:** header `Mycelvion-Receipt`; both signatures (ES256 and ML-DSA-65) with K11's receipt keys; `token` = token `jti`; `action` and `target` match.
4. **Content hash:** the translator recomputes the canonical parameters and content bodies from the actual request (e.g. MIME message, Graph JSON) and compares with `content_hash` and, for writes, with the token's `params`.
5. **Prohibitions:** detectors on the content; active prohibition rules (baseline and default tier rule documents whose type is `prohibition`, verified by signature, evaluated in the guardian's own evaluator).
6. **Limits:** separate for internal and external recipients. **External domains:** at most 2 sends per agent and recipient domain in 24 h (Actarius default). **Internal domains** (the installation's accepted domains): at most 2 sends per agent and **recipient address** in 24 h, so invitations to many colleagues are not blocked; mass messages go through K07 campaigns, never `mail.send`. All values configurable. How they are counted is in 2.7. Outbound requests to external agents (ADR-0027) pass the guardian of the A2A route like any send: allow-listed agent, content detectors, limits per external domain.
7. **Forward** the request as rebuilt in 2.1, or **stop** it. Before the guardian forwards, it opens the connection to the target and then marks the token as used (2.5). What the sender gets back is in 2.3.

Each block writes `h.guardian` to K13, uses up the token and publishes `k20.blocked` (2.8); the answer goes out only when K13 has confirmed the entry. A halt is no block (ADR-0014): it writes the same entry, if K13 is there, with the reason `halted`, but no event. A guardian holds no credential and is not a crossing, so it never writes `t.step`; K11 does (ADR-0033). Allowed requests are not evidenced again by the guardian (K11 already did); the guardian keeps a local count for reconciliation. What an agent does not get, for whatever reason, counts in `refusals` for K15 (K15 LLD 2.1), with tool and type of the action, as soon as the signature of the token is valid.

Verification keys and prohibitions are read when the guardian starts and every minute after that. Those it has are used for at most five minutes while K18 or K11 does not answer; then the guardian halts (K20-D4). When token or receipt name a key that is newer than those the guardian has, it reads the keys once more before it decides, because K18 signs at once with a new key after an emergency rotation (K18 LLD 4.7); without an answer that is a halt (`keys`) and no block. After a failure it asks K11 every two seconds, so it has its prohibitions soon after K11 has them, also after a halt, which stops the list of K11 like everything else. Without prohibitions that count the unit is not ready.

---

### 2.1 Strict request parsing

A guardian and its target must never read the same request differently (parser differential, request smuggling). Every translator therefore:

- **Allows only listed routes:** an allow-list of method, route and query parameters per action type; for package types routes and schema are those of the admitted package (K11 LLD 2.3), taken over into the configuration of the guardian (5.1). The guardian does not take them from K04 by itself: a new package must not open a way to a target before those who answer for the guardian have seen it. Anything else is blocked with `unsupported_request`, including Microsoft Graph `$batch`, JSON batching and unlisted content types.
- **Rejects ambiguous framing:** TLS ends at the guardian. Requests with both `Content-Length` and `Transfer-Encoding`, repeated length headers, obsolete line folding, or paths with double encoding or dot segments are blocked.
- **Rejects ambiguous bodies:** JSON with duplicate keys, invalid UTF-8, numbers outside I-JSON (RFC 7493) or fields not in the action type's schema; multipart only for action types with attachments and only with the declared parts; MIME (SMTP) parsed into a strict structure with a nesting limit.
- **Forwards what it checked:** the guardian rebuilds the request from its parsed form (canonical headers and body) and sends that upstream, never the original bytes. Parameters and `content_hash` are computed from the same parsed form, with the recipe in K11 LLD 2.2. The guardian normalises nothing: it takes the parameters as they are in the request, so an adapter that leaves something out or writes it differently is blocked.

**REST.** The parameters of an action are in the request once and in one way, so that adapter, guardian and target cannot read it differently:

| Part of the request | Rule |
|---|---|
| Method, path | One of the configured routes. A segment `{name}` is the parameter of that name, `{$target}` what the tool calls the target. Values are percent-encoded: every byte except `A–Z a–z 0–9 - . _ ~` as `%` and two capital hexadecimal digits; any other spelling of the same value is blocked. A value with a slash, a backslash, a percent sign, a question mark, a number sign, a semicolon or a control character, and `.` and `..`, cannot be in a path. Some servers cut off what follows a semicolon, so `..;` would lead them one level up. Others decode the path and read it again, so `7?` or `7#` would end it there |
| Query | None |
| Parameter that names the target once more | The same as the target, else the request is blocked (`place`): the tool could follow either of them. `place` of a route says which parameter has to be what the tool calls the target, e.g. `location` of `file.write` (5.1). What K11 derives from the target (`derived` in the catalogue, `from` of `mail.send`) has to be there and has to be its name, without any setting |
| Body | One JSON object, `application/json` in UTF-8, with all other parameters as members, at most 1 MB. `DELETE` has none |
| Credential | In the configured header, `Authorization` by default. Forwarded unchanged, never stored or logged |
| Idempotency key, correlation value | In the configured headers, forwarded unchanged; the correlation value has to be the `jti` of the token, else the request is blocked (`header`) |
| `Mycelvion-*`, `traceparent`, `tracestate` | For the guardian; they end here, because they name people and agents by pseudonym |
| `Host`, `Accept`, `Accept-Encoding`, `User-Agent`, `Content-Type`, `Content-Length`, `Connection`, `TE` | The guardian writes its own |
| Any other header | Blocked, because the target could give it a meaning that nobody has checked |

### 2.2 Code messages from K01 (ADR-0030)

One-time codes for the E1 level are sent by `k01-front`, not by an agent, so they carry no action token. The SMTP translator and one REST route per SMS provider accept such a message instead of steps 2 and 3 only when all of these hold:

- the client certificate is the `k01-front` K22 certificate of the installation (mTLS);
- for the code template, the feature `front.contact-verification` is on in the "public front" area; for the link template, `front.verify-magic-link` is on (K18 LLD part 2). Each template needs only its own feature (G-49);
- exactly one recipient, no attachments, no HTML, and no links except, for the link template, exactly one link of the form `https://<front host>/ext/v1/links/<token>` (ADR-0031);
- the body equals the front area's code or link template for one of its languages, with only the code (6 to 8 digits) or the link token and the expiry filled in; templates and the SMS route live in the guardian's own configuration (5), never in K01;
- at most 5 code messages per recipient address in 24 hours, besides the limits of K01.

Halt (step 1), strict parsing (2.1) and the remaining steps apply unchanged. Anything else is blocked with `template_mismatch` (`h.guardian` with `source: k01-code`). Where the SMS provider or the smarthost needs a credential, `k01-front` holds it through a K18 secret reference and puts it in the request; the guardian forwards it unchanged and holds none (ADR-0033).

### 2.3 What the sender gets back

The answer of a target goes through the guardian, and a target could write one that looks like a block. So every answer has the header `Mycelvion-Guardian`, which only the guardian sets and which it removes from answers of the target ([`k20.stop.v1`](../../../contracts/k20-stop.schema.yaml)):

| Header | Status | Meaning | What it means for the execution |
|---|---|---|---|
| `forwarded` | That of the target | The answer of the target, at most 1 MB, without redirection followed | What the target says |
| `stopped` | 403 | Block. A problem with the reason and the `jti` of the token | `blocked`, but only with the event that says that nothing was sent (2.8); else `unresolved` |
| `stopped` | 503, 501 | Halt, target not reachable, the body did not arrive as a whole, no time left, or not built yet. A problem as well | Nothing took place |
| `unanswered` | 502 | The request was forwarded, but no complete answer came back in time | `unresolved` |
| `routes` | 200 | The answer to the question which requests the guardian takes (below) | None; nothing was asked of the tool |

From the answer of a target the guardian also removes what concerns only their connection (RFC 9110, 7.6.1). That a request was `unanswered` stands in the evidence chain as `system.refused` with the operation `forward`; if K13 does not take the entry, the sender still gets `unanswered`, because what was sent cannot be taken back.

**Which requests the guardian takes.** The adapter of K11 has no routes to a tool of its own. It asks the guardian with `GET /` on the listener for the tool ([`k20.routes.v1`](../../../contracts/k20-routes.schema.yaml)). No route has the method `GET` or an empty path, so nobody can take the question for a request to the tool.

- Only the senders in the configuration get the answer, and a halt of the tool or an unknown halt state stops it. It needs no action token, because it says nothing about the content of the tool and changes nothing. There is no entry in K13 for it, only for a refusal.
- It has the tool with the versions of the configuration, the names of the headers and the routes. It has neither the address of the tool nor a credential. It names a target only where a route is for this one alone; such a route can also have what the tool calls it as a fixed part of its path. For any other route K11 knows this from its own configuration.
- The adapter chooses the route by action type and target. If there is none, or if the version of the tool is another one, it sends nothing. For action types from packages it also compares the routes with those of the package (K11 LLD 2.3).
- Instances can have different configurations for a moment. A request with a route that the other one does not know is blocked (`route`).

The guardian never sends a request twice, also not after an error of the connection. The SMTP translator says the same with reply codes.

**When the time of the sender ends.** The guardian ends its work a little before the deadline of the call, as every component does (interface catalogue 5), so that the sender still waits when the answer comes. What it says depends only on whether the request has gone out:

- Until then it can give up at any point: while it reads the body, asks others or waits for its database. The answer is `stopped` with `k20.unavailable.deadline`, and the request is not sent afterwards either. The token can be used up already (2.5). A request that the guardian was about to block, but could not read the token of in time, ends like this as well, without an entry and without an event.
- From the moment it begins to send, the end of the time is never `stopped`. The answer is `unanswered`, because the target can have acted.

If K13 is slow to confirm the entry about an `unanswered` request, or that about a block, the answer can still come too late. The sender then hears nothing, which K11 takes for `unresolved`, and that is always safe.

### 2.4 Reasons

The entry `h.guardian` has the reason and the exact check behind it; so has the log of the guardian. The sender learns only the reason.

| Reason | Check |
|---|---|
| `halted` | `halt`; or what is missing: `halt_state`, `keys`, `provider`, `rules`, `memory` |
| `token_invalid` | `missing`, `malformed`, `signature`, `early` (issued in the future), `expired`, `epoch`, `not_consumed` (K19 has not seen K11 consume it, or does not know it), `revoked`, `used` (by a request that went to the tool, or by a block) |
| `token_mismatch` | `action`, `tool`, `target`, `area`, `step`, `mode` |
| `receipt_invalid` | `missing`, `malformed`, `signature`, `token`, `action`, `target` |
| `content_mismatch` | `params`, `content` |
| `prohibited_content` | The rules that have spoken, in `rules` |
| `limit` | `external_domain`, `internal_address` |
| `unsupported_request` | `framing`, `route`, `query`, `header`, `media_type`, `body`, `schema`, `size`, `attachments`, `place` |
| `template_mismatch` | `sender`, `recipient`, `text`, `limit` (2.2) |
| `internal` | An error of the guardian itself |

The `jti` stands in entry, event and answer only when the signature of the token is valid. Everybody can write an ID into a token that nobody has signed, and K11 would take the execution with this ID for blocked.

A request can be blocked before its token is looked at: because of its body, its route or a header. The guardian then reads the token all the same, so that K11 learns which execution has ended and that nothing was sent (2.8). Otherwise a changed route would be enough to leave an execution behind whose end nobody knows. Reason and check stay those of the request, whatever is wrong with the token. If its signature is not valid, or K18 gives no keys, there is no `jti`.

**A body that does not arrive is no block.** When the connection of the sender breaks in the body, or the body takes longer than 30 seconds, the request ends with `k20.unavailable.incomplete`; if the sender does not wait that long, with `k20.unavailable.deadline`. That is a fault of the network and says nothing about the request: there is no entry and no event, the token stays as it is, and nothing counts as a refusal. Only a body in chunks (`Transfer-Encoding`) is blocked (`framing`) also when it does not arrive, because it is forbidden in any case. A halt comes first here as well (2, step 1).

### 2.5 One use

K19 makes sure that K11 consumes a token once. The guardian makes sure that a consumed token reaches the target once: without it a sender that is faulty or taken over could send the same valid request twice.

- After all other checks one statement in the database of the guardian adds the `jti` to the used tokens. Whoever has added it forwards; everybody else is blocked (`used`). The limits of step 6 are counted in the same statement (2.7). So two instances never both forward. Only a halt, the end of the token and the end of the time can still stop a request after that (2, step 1).
- A block uses up the token as well, together with its event (2.8). K11 never repeats a step that was blocked (K11 LLD 4), so nobody needs the token any more. A halt leaves the token as it is, also when the request could not be read, unless it comes after the token was marked (2, step 1).
- If the database does not answer, or its answer is lost, nothing is forwarded.
- A used token is forgotten an hour after it has expired.
- The guardian cannot know whether a token was used that was issued before its database began. It answers as without a database (`memory`), and K11 can try again with a new token. The clocks of K19 and of the database may differ by 30 seconds, so nothing passes in the first half minute of a new database.
- After a loss the guardian begins with an empty database, never with a backup, which would not know the last tokens. It gets a new database only when all its instances are stopped. An instance that is still connected with the old one would let a token through that another instance lets through as well, and the event about a block would say that nothing was sent (2.8), because neither database knows of the other one. The limits begin at zero then. After a restore of the platform K19 begins a new epoch, and no token from before is valid (K19 LLD 6).

### 2.6 Prohibitions

- **Rules.** The guardian evaluates the active rule documents of the type `prohibition` ([K11 LLD](../K11-action-gateway/lld.md) 3.2): the shipped ones and those of the area of the token, as far as their `action_types` name the action.
- **Trust.** Before it takes over a list it compares the hash of every document with the content and verifies both signatures, also for the other types, because the type is a part of what is signed. One document that does not fit, that is not active or that is there twice makes the whole list doubtful, and so does a list without a shipped prohibition. The guardian then goes on with the list it has until that is too old (2, step 5). It cannot see that K11 has left out something else.
- **Evaluator.** It is another one than that of K11 (`regorus` instead of OPA), so a mistake in one of them does not let something pass in both. The cases in [`k11-rule-corpus.yaml`](../../../contracts/k11-rule-corpus.yaml) say what a rule means; both have to pass them.
- **Question.** A rule sees the request alone: action, mode, target, parameters and what the detectors of the guardian have found (3).
- **Answer.** A rule that speaks blocks the request. A rule that has no answer, because it cannot be read, fails or takes longer than 250 ms, could have spoken, so the request is halted (`k20.halted.rules`) if no other rule speaks. Requests that this rule is not about go on. The log names the rule and the line, never a value of the request.

### 2.7 Limits

- **What counts:** a request counts once for every external domain and once for every internal address that it reaches, wherever and however often it names them. The recipients are the parameters that the action type names as such (`to` and `cc` of `mail.send`, `attendees` of `calendar.write`). An internal address counts without the part from a `+` on, because many servers deliver `ada+1` and `ada+2` to the same mailbox. An action that reaches nobody by address counts for nothing.
- **For whom:** for the agent in the action token. If no agent acts, the person or service account for whom the token was issued takes its place.
- **When:** in the statement that marks the token as used (2.5). Requests with recipients go through it one after the other, so instances never let more through together than the limit says. If one limit is reached, the whole request is blocked, and it counts for nobody. A request that has counted keeps counting even if the target did not take it, because the guardian often cannot know that.
- **What the database sees:** an index (HMAC in HKDF-SHA-256) over agent and recipient in place of both. The data key for it belongs to the database: the first instance that needs it lets K18 make it, and the database keeps it wrapped. An open one is renewed every minute and used for at most five.
- **One key for all counts:** each send keeps the name (a hash of the wrapped form) of the key it was counted with. A new key is made only as long as there are no sends, and a request is counted only with the key of the database and only if all sends were counted with it. Otherwise the limits would begin at zero without anybody noticing, so the guardian halts (`keys`) and says so in its health report, until the administrators give it a new database or all sends are older than 168 hours and forgotten; then the limits begin anew, because nothing would count any more. The name belongs to the wrapped form, so the key cannot be wrapped anew (L20-9).
- **How long:** a send stays for the 168 hours that the configuration allows at the most, whatever it says at the moment. So a longer time also reaches back, and instances with different settings do not forget each other's sends.
- **How many:** `limits` in the configuration (5.1): the time in hours (24), requests per external domain (2) and per internal address (2).
- If K18 does not open the key, every request that reaches somebody is halted (`keys`); if the database does not answer, every request (`memory`). Nothing goes on uncounted.
- **What the limits do not cover:** Each guardian counts for itself; an agent that reaches the same recipient through two tools has two counts. A message to many external domains counts once for each of them, and nothing here limits how many there are (L20-8). A send whose count was confirmed too late, or that was stopped after it, was not sent and still counts until its time is over. Two domains of the same organisation outside, two addresses (aliases) of the same mailbox inside, and additions to an address with another separator than `+` count for themselves, because the guardian does not know that they belong together. Action types from packages are not covered (L20-7).

### 2.8 The event about a block

`k20.blocked` tells K11 that it can believe a block, and K21 that there was one.

- **What it says:** the guardian, the reason, the rules that have spoken and the entry in K13. If the signature of the token is valid, also the `jti`, the action type and the agent of the token, and `nothing_sent`.
- **`nothing_sent`** is true if this block has used up the token and no request with it was sent to the tool before. As nobody can use the token afterwards, none ever will. That a request was blocked says less: the sender could have sent the same request before, for example because a connection broke, and the first one could have reached the tool. The second one is blocked (`used`), and whoever took the action for blocked would be wrong. It is also false when the guardian cannot know: when the token is older than its database (2.5), or has ended more than half an hour ago and may be forgotten.
- **For whom it speaks:** only for the guardian that the event names. If the token is for another tool, or for a version that this guardian is not configured for, `nothing_sent` is false and the token is not used up: another guardian may have sent a request with it, and knows it only in its own database.
- **When K11 may take an execution for blocked:** when an event with the `jti` of its token and `nothing_sent: true` has come from the guardian it has sent the request to. A repeated request can cause further events about the same token with `false`; they change nothing. The entry `h.guardian` does not have this information.
- **The way:** one statement in the database of the guardian uses up the token, finds out whether it was the first to do so, and puts the event into the outbox. A block and a request with the same token at the same time therefore agree about who was first. From the outbox the event goes to the transport ([rust-events](../../../libs/rust-events/README.md)).
- **When it is written:** after K13 has confirmed the entry, which it names, and before the sender gets the answer. If K13 does not confirm, there is no event, and the token stays as it is.
- **What fails does not change the block.** Without the event transport the event waits in the outbox. If the database does not take it, it waits in the memory of the instance, at most 1,000 of them, and is tried again every five seconds; the token is used up only then. If another instance has sent a request with it by then, the event says so. Both are in the health report. The first blocks of an outage wait two seconds for the database, all later ones not at all.
- **What is lost:** an event that finds no place in the memory, that does not have the form of the contract, or that the database refuses for good. It is not tried again, so it does not hold up the others; the log names the `jti` and the entry in K13, and the health report counts it. An event is also lost if the instance ends while it waits, or between entry and event. K11 then takes the end of the execution for unknown, which is always safe.
- **The same event twice:** if the answer of the database was lost and the event has already been sent, it is sent again with the same ID and `nothing_sent: false`; the transport drops the second one within an hour. Whoever gets both all the same goes by the first one, because `false` takes nothing back.
- **Rights:** only units of K20 can publish on `mycelvion.k20.verdicts`, by the name in their certificate (ADR-0036). The event names its guardian, because all guardians of an installation share this subject. So each of them has a name of its own in its certificate, and K11 finds it in its configuration of the tool (`k11.configuration.v1`, `guardian.name`). **Open:** the event transport proves only that some guardian has spoken, not which one, so where there are two, one can say in the name of the other that nothing was sent, and K11 believes it; proposal: a subject for each guardian, on which only its own certificate can publish, compared by those who follow (L20-10).

---

## 3. Detection profile

The guardian has detectors of its own, so that a mistake in those of K11 does not let something pass here as well. They are written from the description in [K11 LLD](../K11-action-gateway/lld.md) 3.2 and not from the code of K11, and both have to pass the cases in [`k11-detector-corpus.yaml`](../../../contracts/k11-detector-corpus.yaml). Beyond those cases one of them may find what the other does not.

Published per version (API `GET /v1/profile` and in the documentation):

| Category | Detected | Not detected |
|---|---|---|
| IBAN | Plain, with separators, split over lines, Base64, spelled out as words (DE, EN) | Paraphrases, images, references ("as in the last mail"), encrypted attachments |
| Recipients | How many, how many of them inside the organisation, the domains of the others | Forwarding rules in the target |
| Amounts | A number and the sign, code or name of a currency in the same line, in German, English or Swiss form, also in thousands, millions and billions. If it can be read in two ways, the larger amount counts | In words, without a currency, currencies that are not listed in the code |
| Personal data | Addresses of mailboxes; telephone numbers with the code of a country, with the zero before the area, or behind a word such as "Tel."; national numbers of Estonia, Lithuania, Germany (tax and pension insurance), Austria and Switzerland; account numbers | Names, addresses of houses, descriptions of people, numbers of other countries |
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
| Keys | Its own mTLS certificate from K22, which K11 cannot use. A guardian signs nothing. For the limits it has a key of its own in K18 (`k20.data`), so that its database shows no recipient (2.7) |
| Configuration | Own GitOps path with its own approvers |
| Network | Targets accept traffic only from guardian egress (SMTP relay restrictions, Graph conditional access by IP, firewall rules) |
| Instances | ≥ 2 per translator |
| Database | One per guardian, shared by its instances. What it has confirmed must not get lost when another server takes over, so a standby is synchronous. It needs no backup (2.5) |
| Latency | p95 ≤ 30 ms added (without large attachments) |

### 5.1 Configuration

One document per guardian ([`k20-configuration.schema.yaml`](../../../contracts/k20-configuration.schema.yaml)): the tool and the versions it was checked for, the mail domains of the organisation, the senders, the targets, action types from packages, the limits (2.7), and the way to the tool with its routes. K11 has the domains in a document of its own; two lists that do not agree show in what K11 allows and the guardian blocks.

```json
{
  "tool": { "id": "erp-payments", "versions": ["3.2.0"] },
  "domains": ["example.org"],
  "senders": ["k11-adapter-rest"],
  "targets": [{ "name": "erp:company-01", "resource": "company-01", "area": "finance" }],
  "limits": { "hours": 24, "external_domain": 2, "internal_address": 2 },
  "rest": {
    "address": "https://erp.example.org/api/v2",
    "trust_anchor": "-----BEGIN CERTIFICATE-----…",
    "routes": [
      { "action": "payment.create", "method": "POST", "path": "/companies/{$target}/payments" }
    ]
  }
}
```

The guardian does not start when the document contradicts itself: a route of an action type that nobody knows; a package type with the name of a product type; a path that names a parameter which the type does not have, does not require, or which is neither a text nor a whole number; a route with both `{$target}` and `target`, or with neither; a target that is not in the list, or that stands there twice; a target whose resource cannot be in a path (2.1); a route for an action type with a place that has neither `place` nor `place_inside`, both, or another parameter, or `place_inside` where the place is always the target; a `place` that is not a text which every request has, or that cannot be the resource of a target of the route, because this is not in Unicode NFC or does not fit the schema of the parameter; two routes that can match the same request, or that are for the same action type and target, because a sender would have to guess; a header for the tool that the guardian writes itself. Two resources that differ only in upper and lower case are two targets here, although a tool may take them for one; whoever writes the document has to know that.

**Only one guardian for now.** An installation can have only one guardian, and so only one tool behind a guardian, until each of them has a subject of its own for its events (2.8, L20-10). The unit has the fixed name `k20` in its certificate, so nobody could tell a second one from the first. K11, which believes the events, refuses a second guarded tool and any other name at its start (K11 LLD 2.5).

**Place.** An action type of the product says which parameter names a place at the tool (`place` in [`k11-action-types.yaml`](../../../contracts/k11-action-types.yaml)). A route for such a type has to say what that place is, because a forgotten comparison would look like a deliberate one:

- **`place`:** it is the target. The guardian compares the parameter with the resource in its own configuration, character by character and without any conversion. K11 has brought the parameter into Unicode NFC at the declaration (K11 LLD 2.2), and nothing changes it after that. A route whose path names the target is for all targets, so the parameter must be able to have each of their resources as its value. If one does not fit, routes with a `target` of their own serve the others.
- **`place_inside`:** it is a place inside the target, for a tool that knows such places. Only a type that the catalogue allows it for can have it (`place_can_be_inside`): `file.write`, but not `ticket.create`, whose `system` is always the target itself. Then nobody compares it, neither the guardian nor K11, and an action that is permitted for the target can reach every place in it. It is no notice in the health report, because a notice that never goes away hides the next one. An administrator sees it in the document that its approvers have accepted (section 5) and in a line of the log at every start. The answer to the question about the routes says it too, but only senders get that one (2.3).

**Who compares.** Two units compare `place`, each with the resource in its own configuration: the adapter of K11 (`k11-adapter-rest`, K11 LLD 4.1), which gets the word for it with the routes (2.3), before K11 consumes the token and once more before it sends, and the guardian before the tool. The adapter refuses an action for another place with `k11.invalid.parameters`, and no token is used up; the guardian blocks it. K11 carries out no action yet, so until then only the guardian's comparison is in use (section 9). Action types from packages do not say whether they have such a parameter, so a route for them can have `place`, but nobody asks for it (L20-11).

The connection to the tool is TLS 1.3 with `X25519MLKEM768`, and its certificate has to come from the configured trust anchor and carry the host name of the address. `classical_tls` allows a key exchange without a post-quantum part for this one tool. That and a certificate without ML-DSA are registered exceptions (section 9), and each use of them is counted.

The guardian opens a connection for every request, within five seconds, sends one HTTP/1.1 request on it and ends it after the answer. No session is resumed, so every request finds out anew whether the tool is still the right one. A redirection is an answer like any other. A tool that wants another protocol, or answers with more than 1 MB, has given no complete answer (2.3).

---

## 6. Tests

All Actarius guardian tests; differential corpus with K11 detectors; parser corpus (request smuggling, `$batch`, duplicate JSON keys, double encoding, nested multipart, mixed MIME) where the guardian must block or forward exactly what it checked; shared hash corpus with the K11 adapters; bypass attempts (direct target access without guardian), replayed tokens, receipts for other targets, content changed after K11, halt and key outage (fail-closed), probe failure handling.

Code messages: certificate of another component, a second recipient, a link or changed text, and the sixth message to one address in 24 hours are blocked.

---

## 7. Failure cases

The codes are in [`k20-errors.yaml`](../../../contracts/k20-errors.yaml), each with what to check first.

| Case | Behaviour |
|---|---|
| No current state of K14 | Halt, `k20.halted.halt_state` |
| K18 or K11 gives no keys or rule documents for five minutes, or a rule document is not valid | Halt, `k20.halted.keys` or `k20.halted.rules` |
| K19 does not say the state of a token | Halt, `k20.halted.provider` |
| Own database unavailable, or younger than the token | Halt, `k20.halted.memory` |
| K18 does not open the key that hides recipients, for five minutes or since the start; or somebody has replaced this key or taken it away while sends count | Halt, `k20.halted.keys`, for requests that reach somebody by address; the others go on |
| K13 does not confirm the entry of a block | The request is stopped all the same; the sender gets `k20.halted.evidence`, and there is no event, so K11 believes no block |
| Event transport unavailable, or the own database does not take the event | The block holds; the event waits and is shown in the health report (2.8) |
| The body of a request does not arrive as a whole within 30 seconds | `k20.unavailable.incomplete`; no block, and the token is not used up (2.4) |
| Target not reachable, or with another certificate | `k20.unavailable.target`; the token is not used up at the guardian |
| Target gives no complete answer in time, or one that is too large | `k20.unavailable.no_answer`, header `unanswered`. The guardian does not ask again |
| Less than a second left for the target, or the time of the call ends before the request was sent (2.3) | `k20.unavailable.deadline`; nothing is forwarded |

---

## 8. Threats and countermeasures

K20 is part of the action path (guideline 6.1, OWASP ASVS level 3).

| Threat | Countermeasure | Test |
|---|---|---|
| Somebody goes around K11 and sends to the guardian | Senders by certificate; a token of K19 that K11 has consumed; a receipt with two signatures of K11 | Foreign sender, forged token, token that is still open, receipt with one signature |
| K11 is faulty or taken over and sends something else than was decided | Hashes over what really arrives, compared with the token of K19 and with the receipt | Every parameter changed, added and left out |
| A valid request is sent twice | One use (2.5) | At the same time to several instances, and after a restart |
| An agent sends to one recipient through several instances at the same time to get past a limit | All of them count in one statement, one after the other (2.7) | 30 requests at three instances |
| Somebody orders a halt while a request waits for the database | Halts and time are checked again directly before the sending (2, step 1) | Halt, unknown halt state, end of the token and end of the time during the mark on the token |
| A block is reported for an action that has taken place, because the same request came twice | `nothing_sent` in the event (2.8) | Used token, token older than the database, block and request at the same time |
| Somebody replaces the key of the counts, or deletes it, so that the limits begin at zero | One key for all counts (2.7) | Key replaced and key deleted while sends count |
| Somebody who can read the database of the guardian learns who writes to whom | Indexes made with a key that only K18 opens (2.7) | Search for agent and recipient in the table |
| Somebody changes the prohibitions on their way from K11 | Hash and both signatures of every document, and no list without a shipped prohibition (2.6) | Every signed member changed, foreign and missing signature, empty list |
| K11 is faulty and permits an action for one place while a parameter names another one | The guardian compares both with its own configuration (2.1, 5.1) | Other place, other spelling, name instead of resource, derived parameter missing; a route that does not say what its place is |
| A request that guardian and target read differently | Strict form, rebuilt before it is sent (2.1) | Parser corpus |
| A route in the configuration belongs to another action than it says. K11 has no second list, so both use it, and no comparison shows it | The document has approvers of its own (5), who check each route against the documentation of the tool; types from packages are compared with their package. Target, parameters and hashes are still compared with what K11 and K19 have decided | Two routes for one action type and target; a route whose path does not fit the parameters of its type |
| Somebody learns from the guardian how to reach the tool | Only senders get the routes, and nobody the address of the tool. A target is named only where a route is for it alone (2.3) | Foreign sender; answer compared with the configuration |
| A target forges a block or a success of the guardian | Header that only the guardian sets (2.3); K11 believes a block only with the event (2.8) | Target that sends the header itself |
| Somebody blocks the execution of another by its ID | The `jti` counts only with a valid signature (2.4) | Forged token with the ID of another |
| The guardian leaks the credential of the target | It never stores or logs it and sends it only to a server with the configured trust anchor | Log of a whole run searched for it |
| The guardian is overloaded to let something pass | Bounded queues and sizes; a full guardian refuses | More requests than places |

---

## 9. Deviations

| Rule | Deviation | Why |
|---|---|---|
| All of sections 2 to 6 | The guardian takes the requests to a tool with a REST interface, does all steps of section 2 and sends them on. The detectors (3) are there, except the one for attachments, so a request that names files is blocked (`attachments`). The event about a block is there, and K11 follows it, but K11 carries out no actions yet (K11 LLD 10). The operations of the contract, the probes, code messages (2.2), the local count for reconciliation, and the translators for Graph, SMTP and Envoy are not built either | Built step by step |
| A request that could be read in two ways is blocked (2.1) | The HTTP library joins two `Content-Length` headers with the same number before the guardian sees them | RFC 9110, 8.6 allows it, and the request to the tool gets a new header anyway |
| K11 compares the parameter that names a place with the target as well (5.1) | The adapter of K11 does, but no operation of K11 calls an adapter yet | Follows with the execution of actions at K11 (K11 LLD 10) |
| Certificates carry ML-DSA (guideline 7.4) | A tool may show a classical certificate if it comes from the configured trust anchor | Registered exception for the operators of tools outside the installation, whose authorities issue no others yet. It matters only for somebody who can forge a signature at the moment of a connection; what was recorded stays secret. Counted in `mycelvion.k20.tls.classical_handshakes`, kind `certificate`. Review 30 Jun 2027 |
| The key exchange has a post-quantum part (guideline 7.4) | With `classical_tls` a tool is reached without one | Registered exception for a tool that cannot do better, switched on for this tool by the administrators of the guardian. Counted in the same measurement, kind `key-exchange`. Review 30 Jun 2027 |

---

## 10. Open points

| No. | Point | Proposal |
|---|---|---|
| L20-1 | Graph conditional access by IP for app-only access | Check per customer tenant; Conditional Access for workload identities needs a Microsoft Entra Workload ID licence and covers single-tenant service principals only. Without it, the bypass is a residual risk recorded for that target and detected by H5 (ADR-0033); the guardian never holds the credential |
| L20-2 | Guardians operated by the customer at site A/B | Allowed and recommended for independence |
| L20-3 | The guardian forwards action token and receipt to nobody. A target of class A outside the platform that checks them itself would need both | Add a switch to the configuration with the first such target |
| L20-4 | Attachments of `mail.send` are references to K09 in the parameters, but contents in the request. A translator cannot compute the hash of the parameters from the request alone | K11 also sends the parameters it has hashed for such types, and the guardian compares each of them with what it reads; to be settled with the first adapter for mail |
| L20-5 | Contents besides JSON (files, multipart) through the REST translator | With the first action type that needs them; blocked until then |
| L20-6 | The guardian does not learn that the certificate of a tool was revoked | A narrow trust anchor, best the authority of the tool itself; its operator tells the administrators, who change the anchor. Checking revocation lists would need another way out for each guardian |
| L20-7 | Action types from packages do not say which of their parameters are recipients (`k11.action-package.v1`), so no limit and no fact about recipients covers them. The guardian names them in its log when it starts | The package contract names them as the catalogue of the product does (`recipients`), before a package with a type that sends messages is admitted |
| L20-11 | They do not say either which parameter names a place at the tool. The guardian cannot ask for `place` or `place_inside` in their routes, so nobody notices when the comparison was forgotten | The package contract names it as the catalogue of the product does (`place`), before a package with a type that has such a parameter is admitted |
| L20-8 | Nothing limits how many recipients or external domains one message reaches, beyond the 50 in `to` and 50 in `cc` of a mail and the 100 of an invitation (`k11.action-types.v1`). K16 counts every recipient for itself and the message once (K16 LLD 3.2), K19 does not look at them, and the rule `default.text.recipient-outside` of K11 permits other organisations only by an exception of the area (K11 LLD 3.2) | To be decided: a number per message, and where. Proposal: a condition in the rulebook of K11, whose rules already see the number of recipients and the external domains, and the same number here as a second barrier |
| L20-9 | The name of the key of the counts is a hash of its wrapped form (2.7). Wrapping the same key with a newer version of `k20.data` would give it another name and halt every request with recipients until all sends are forgotten, so K18 can never drop the version that opens it | Before keys are wrapped anew: a name made from the key itself, e.g. its index over a fixed text, which stays the same however the key is wrapped |
| L20-10 | All guardians publish on the same subjects, and the name of the guardian in an event is only what its sender says (2.8). A guardian that somebody has taken over and that knows the ID of a token, for example from K19's list of revoked ones, can report a block for another guardian. K11 then takes an action for blocked that may have taken place, and a new plan may do it again | Before an installation has a second guardian: the name of the workload becomes the last part of the subject, the rights at the transport allow each guardian only its own, and K11 and K21 refuse an event whose subject and guardian do not agree |
