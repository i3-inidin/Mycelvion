# K01 Access: low-level design, part 4: outer edge and sessions

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md), above all 2 (channels), 5 (limits) and 7 (security) |
| **Decisions** | [ADR-0018](../../decisions/ADR-0018.md) (post-quantum), [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0038](../../decisions/ADR-0038.md) (caller authentication), [ADR-0042](../../decisions/ADR-0042.md) (errors) |
| **Contracts** | [`k01-web.openapi.yaml`](../../../contracts/k01-web.openapi.yaml), [`k01-api.openapi.yaml`](../../../contracts/k01-api.openapi.yaml) with [`k01-api.halts.yaml`](../../../contracts/k01-api.halts.yaml), [`k01-errors.yaml`](../../../contracts/k01-errors.yaml); K02's side in [K02 LLD part 4](../K02-identity/lld-sign-in.md) |

People reach only K01. Whoever calls from outside has no certificate of the installation, and what goes back is read by somebody the platform may not know. This part says who may call, how a session begins and ends, what leaves the installation, and what the door to the outside is made of.

---

## 1. Who calls, and how they prove it

| Caller | Proof | What they reach |
|---|---|---|
| The web application in a browser | Cookie of its session (section 3). A request that changes something also has the value `csrf` of the session in the header `Mycelvion-CSRF` | `k01.web.v1`, `k01.api.v1` |
| A person's own program | Access token from K02 with a proof of its key in the header `DPoP` (RFC 9449) | `k01.api.v1` |
| A person's MCP client | The same | `/mcp` (part 1, 2.3) |
| The customer's IDM | Bearer token of its connection, which only K02 can check | `k02.scim.v1` (section 5) |
| An agent of the platform with a `disclose` step (ADR-0022) | Certificate and step token, as in every call between components | `requestAgent` and `getAgentRequest`, inside the installation only |

External customers and callers never come this way; they have their own entries with their own addresses (parts [2](lld-external.md) and [3](lld-voice.md)).

- **One audience.** The tokens of all channels are made out to `k01`: K02 knows only components as audiences. What a program may do follows from its scope and from the rights of the person, not from the channel for which it got its token.
- **People only.** K01 refuses a token with an agent in its actor chain. Agents ask K05 themselves, with a step token of their plan (K02 LLD part 2, 4.1). For AI applications that people use as MCP clients, part 1, 2.3 says what they may do.
- **K01 makes the context.** Every call from outside gets its purpose, run and trace here. What the caller sends for them is not read: the purpose is part of every decision about rights, and the run is how the evidence chain finds everything that belongs to a call. Each answer names its run in the header `Mycelvion-Run`.

The operation says what somebody wants, so it has the purpose:

| Purpose | Operations |
|---|---|
| `answer-question` | Conversations, questions, search, passages |
| `learn` | What a person thinks of an answer (`giveFeedback`) |
| `act-on-behalf` | What agents do: tasks of the personal assistant, requests to agents and their directory, referrals, unresolved actions |
| `personal-memory` | What belongs to the person: messages, delegations, budgets, memory, assistant, standing orders, inbox, activity |
| `audit` | Requests about the person's own data |
| `operations` | Halts, reports about agents, tools and components, incidents, obligations |
| `system.sessions` | The session itself: `getSession`, `glanceAtSession`, `continueSession`, `chooseArea`, `signOut` |
| `system.provisioning` | What the customer's IDM pushes (`k02.scim.v1`) |

**Limits.** A person can make 600 calls in a minute with each of their clients, and ask the assistant 60 questions among them (part 1, 5). The web application is one of the clients. K01 counts in its database, so that all instances count together, and refuses everything beyond with 429 `unavailable.too_many` and `Retry-After` until the next minute. When it cannot count, it refuses. What a person does with halts (3.3) counts for itself, 120 a minute, so that nobody who has asked for much is kept from stopping something. A count is removed as soon as its minute is over, so nobody can see in it when somebody was at work.

Before a sign-in, nobody knows whose request it is. There K01 only bounds how many requests it works on at the same time. A limit for each address of a device belongs in front of K01, because K01 itself keeps no such addresses (section 5).

### 1.1 What other components answer

K01 keeps neither conversations nor knowledge, nor what the platform knows about a person. It hands these operations on, for the person, with a token for the component that has the answer:

| Operation of `k01.api.v1` | Who answers |
|---|---|
| `listConversations`, `startConversation`, `getConversation`, `deleteConversation`, `ask`, `giveFeedback` | K05, in the operations of the same names |
| `search`, `cite` | K09, in `retrieve` and `getPassage` |
| `myReferrals`, `decideMyReferral`, `listUnresolved`, `getExecution`, `resolveExecution` | K11, in `listApprovals`, `decideReferral` and the operations of the same names |
| `agentDirectory` | K04, in `listDirectory` |
| `myMemory`, `remember`, `changeMemory`, `forget` | K12, in `listMyMemory`, `addInstruction`, `changeMyEntry`, `deleteMyEntry` |
| `myBudgets` | K16, in `listBudgets` |
| `myPrivacyRequests`, `privacyRequest`, `getPrivacyRequest`, `getPrivacyExport`, `getPrivacyProof` | K17, in `listRequests`, `openRequest`, `getRequest`, `getExport`, `getProofPackage` |
| `reportBehaviour`, `listIncidents`, `getIncident`, `updateIncident`, `revalidateIncident`, `listObligations` | K21, in the operations of the same names |
| `listHalts`, `listHaltScopes`, `getHalt`, `orderHalt`, `confirmHalt`, `releaseHalt` | K14, in the operations of the same names; what K01 adds is in 3.3 |

K01 itself answers `myMessages` and `seenMessages`, from its queue (part 1, 5.1).

- **Only what the contract of K01 knows goes on:** the path, the parameters it names, and the body. No other parameter, no other header and no cookie. The channel of a new conversation comes from K01, whatever the request says about it.
- **The component decides who may see and do what.** K01 only narrows what is a person's own matter: `myBudgets` asks for the budgets of the person, also when they may see all of the area, and `privacyRequest` has no place for the name of somebody else. The same people do that in the views for their role (part 1, 3).
- **The key `Idempotency-Key` goes on as it is.** The component remembers it for the person and the operation, so nobody can meet the key of somebody else.
- **The answer comes back as it is,** after the check against both contracts.
- **What the person can change, they learn.** The component refuses in its own words, and K01 says what these mean outside:

| The component says | The person gets |
|---|---|
| Class `invalid` | `invalid.not_found` or `invalid.request`, with its `detail` |
| Class `conflict` | 409 `conflict.state`; the `detail` is the title of its error, a fixed text such as "The conversation is full" |
| `unavailable.overloaded` | The same with `Retry-After`, if the component has named a time |
| Class `forbidden` | `forbidden.denied`, nothing else |
| Class `halted` | `halted.provider`; of K14 more (3.3) |
| Nothing, or something its contract does not allow | `unavailable.provider`, `internal.bad_response` |

**Questions** can take long. K05 may let one wait for its place, and then works on it for up to several minutes.

- **K01 always asks for a stream,** because K05 says in it at least every 5 seconds that it is still at work. K01 waits three minutes for the place, and ends the question when it hears nothing for 15 seconds after that. Whoever wants the answer in one piece gets what the event `done` has.
- **A stream to the person begins at once,** with signs of life every 5 seconds, so that no browser and no proxy gives up while the question still waits. Every refusal after that comes as the event `error`, in the same words and as short as every other error (section 4).
- **Half an answer is none.** If the stream of K05 ends without `done`, the person gets an error, whatever has come before (I-03).
- A proxy of the operator in front of the outer door (section 6) must hand on each event as it comes, and must not end a connection on which something comes every 5 seconds.

## 2. Signing in

```mermaid
sequenceDiagram
  participant B as Browser
  participant K01 as K01
  participant K02 as K02
  B->>K01: GET /sign-in
  K01->>K02: pushAuthorization (state, nonce, PKCE, key)
  K01-->>B: cookie of the attempt, redirect to K02
  B->>K02: sign-in at the customer's IDM (K02 LLD part 4, 3)
  K02-->>B: redirect to /signed-in with code, state, iss
  B->>K01: GET /signed-in
  K01->>K02: token (code, PKCE verifier, proof of the key)
  K02-->>K01: access token for K01, id_token
  K01->>K13: k01.session started
  K01-->>B: cookie of the session, redirect to the application
```

1. **The attempt.** K01 makes `state`, `nonce`, the PKCE verifier and the key that will redeem the code, and keeps them for ten minutes, sealed with `k01.data`. The cookie `__Host-k01-sign-in` (`HttpOnly`, `Secure`, `SameSite=Lax`) says which attempt belongs to this browser; the database has only the hash of its value.
2. **One run.** The run that K01 names in `pushAuthorization` covers everything until the session has begun.
3. **The way back.** The attempt goes with its first use. Its `state` must be the one that comes back, and `iss` the address of K02 (RFC 9207). So nobody can let another person finish a sign-in that they have begun themselves, and a second click does nothing.
4. **The code.** K01 redeems it and checks the id_token: signature with K02's keys, issuer, its own `client_id` as the audience, and the `nonce` of the attempt.
5. **The session.** K01 keeps the session, writes `k01.session` (`started`), and only then sends the cookie. If an entry cannot be written, nobody ever learns the value of the cookie, so there is no session.

**Only a page of K01 begins a sign-in.** Somebody else can have a link to `/sign-in`, on a page, in a mail or in a document. From another site the browser sends no `Strict` cookie, so K01 would not know the session that the new one replaces: the person would find themselves in another area, and the old session would stay open. From another host of the same site, or from a program outside the browser, it would end a session that the person wants to keep, perhaps for one with another account. So K01 begins a sign-in only when the browser says that one of its own pages has sent it (`Sec-Fetch-Site: same-origin`). Otherwise it begins nothing and leads the browser to the page of the application (`return_to`). The application asks for its session itself (section 3): whoever is signed in stays so, and everybody else sees the way to sign in. The link can still lead to the application, which goes on to the sign-in when there is no session; no session is replaced by that.

- **A bookmark** of `/sign-in` works in the same way. Browsers send the same for it as for a link in a mail program (`none`), so K01 cannot tell the two apart.
- **Without this header** nobody knows where a request comes from, so K01 begins nothing either. It does not lead the browser to the application, because its request for a sign-in would have no header either, and the person would go back and forth. They get the page `invalid.browser` instead, and the log says what is missing. Every browser that has the key exchange of the outer door (section 5) sends the header. If it is missing, the browser is older and has come through a proxy of the operator (section 6), or this proxy takes the header away. It must leave all headers `Sec-Fetch-*` as they are. The page has no link, because no address helps this browser.
- **When K01 refuses the request before it looks at it,** for example because it has too much to do, a click on the page of the error comes from K01 and would begin a sign-in. So for a link of somebody else this page also leads to the application, with the connection and without `fresh`.

**A link that names a connection.** A link in an intranet or a mail, or a tile in the portal of a partner's IDM, does not come from K01 either. K01 hands its `connection` on to the application in the address (`<return_to>?connection=…`), so that the sign-in leads to that IDM. The application uses it only for the sign-in that it begins itself when nobody is signed in. `fresh` is not handed on: whether somebody has to prove anew who they are is not for another page to say.

- **What a page of somebody else gains:** it can choose among the IDMs that the operator has connected, and nothing else. It replaces no session, and a new one begins only for somebody whom that IDM knows. Somebody whom several of them know can get the account of the one that the page has chosen, just as they get the one of the first IDM without a name. The application does not show over which IDM they are signed in. Only a value with the form of a connection ID gets into the address, and `return_to` has no query of its own, so nothing else can come along.
- **Whether there is such a connection** is decided at the sign-in, by K02. If there is none, the person gets the page `invalid.connection`: they check the link, or ask whoever gave it to them. Trying again would not help. K02 has a code of its own for that (`k02.invalid.connection`), so nothing else counts as a wrong link. When K02 does not know the redirect address of K01, for example, that is a fault of the installation: the page is `unavailable.configuration`, which counts for an alert (see below). A wrong link does not, because anybody can write one.
- **No list.** K01 has no public list of the connections, and the page does not say which ones there are, because their names can reveal who the partners of the organisation are. Whoever guesses a name learns that it exists: the sign-in leads to that IDM. **Operators therefore choose neutral names for connections,** which say nothing about who is behind them.
- **The session keeps the connection** that its sign-in named, and `getSession` says it, so that the next sign-in of the person leads to the same IDM. Only K01 knows it: a link can be wrong, or somebody signs in another way after all. A session has none if its sign-in named none, and neither has one that a version of K01 without this has begun; the next sign-in goes over the first connection then. While an update of K01 runs, an answer of the old version names no connection either, so a tab can lose it until the new version answers.
- **The page of an error leads back over the same connection.** If a sign-in that a page of K01 wanted cannot begin, the link opens the same address again. If it ends without a session, the link names the connection of the attempt; when K01 has not looked at the attempt, because it has too much to do, it names none. A halt does not stop K01 here: it learns of one from K02, when it has looked at the request. After `invalid.connection` the link names none in any case, because the wrong name would lead to the same page again.

**The key belongs to the attempt,** not to an instance of K01, because the browser may come back to another instance. The tokens of the session are bound to the key of the instance that asks for them. This key is only in its memory: K02 takes an id_token from every instance of the unit (K02 LLD part 4, 4).

| Error from K02, or what else is wrong | What the person sees |
|---|---|
| `access_denied` | Page `forbidden.sign_in`. The reason is in K02's evidence entry, and K01 adds none: anybody can open `/signed-in` with this error |
| `login_required` | K01 begins again with a fresh sign-in (`prompt=login`). If K02 says the same after that, the page `forbidden.sign_in` |
| `temporarily_unavailable` | Page `unavailable.provider` |
| `temporarily_unavailable` with `error_class=halted`: a halt has stopped K02 | Page `halted.provider`. Anybody can write this value into the address, so it only chooses between these two pages, and only for an attempt of this browser |
| `server_error`: K02 cannot use the answer of the IDM | Page `unavailable.configuration`. The person reads that their administrator can see the error, because trying again does not help |
| A connection that K02 does not have (`k02.invalid.connection`, before the sign-in begins) | Page `invalid.connection` |
| A halt behind K02, or no answer in time, when K01 asks K02 itself | Page `halted.provider` |
| Something behind K02 does not work at the moment, when K01 asks K02 itself | Page `unavailable.provider` |
| A code that is not good any more | Page `invalid.sign_in` |
| Every other refusal of K02 when K01 asks it itself: it does not know K01, or not its redirect address, or K01 may not call it at all | Page `unavailable.configuration` |
| A browser that does not say where its request comes from | Page `invalid.browser`; K01 does not ask K02 at all |
| A state that belongs to no attempt of this browser | Page `invalid.sign_in`; K01 does not ask K02 at all |

**When administrators hear of `unavailable.configuration`.** The code has the level `warning`, so there is an alert when it has come five times in 15 minutes (K15 LLD 3), and not for the first person. It has no higher level, because anybody can write `server_error` into the address of a sign-in that they have begun themselves. The log of K01 has every single one. To report the reason is up to K02, which alone knows it.

## 3. Sessions

**The cookie** `__Host-k01-session` has 256 random bits, `HttpOnly`, `Secure` and `SameSite=Strict`. No script can read it, no other site can send it. It ends with the browser.

**The pages are the same for everybody.** After a sign-in the browser comes from another site, so it sends no `Strict` cookie with its first request. The application is therefore a set of files without content, and asks for its session itself (`getSession`). These files need no proof and are operations of `k01.web.v1` like everything else: the page of the application at each of its addresses (`openApplication`, `openConversation`, `openMessages`, `openHalts`), and what the page is made of (`getAsset`).

### 3.1 How the application gets into the browser

The build of `k01-access` makes the files of the application from the unit `k01-web` and puts them into the same image. So a version of K01 always has the application that belongs to it, and the bill of materials and the provenance of the image (K18 LLD 5) cover both.

- **The files belong to the program.** The program has the digest over all files and their names. At its start it reads them, compares, and keeps them in memory. If one is missing, damaged, changed or too many, K01 does not start and says which digest it found. The build of the image lets the program do the same check, so an image with files that the program refuses is never made. Nobody ever gets an empty page or a page without its script.
- **No browser keeps the page** (`Cache-Control: no-store`), so after an update everybody gets the new one. It is the same at each of its addresses.
- **A browser keeps the files that the page names for a year** (`public, max-age=31536000, immutable`). The name of a file has a digest of its content, so a file with another content has another name.
- **During an update** the page of one version can ask an instance with another one for its files. It gets 404, which no browser keeps, and the page asks the person to load it again.
- **Where nothing is,** somebody who opens the address in a browser gets the page for errors with status 404 and a link to the application (section 4). Every other request, such as that of a script or one that is no `GET`, gets the problem `invalid.not_found`. A file that is not there, under `/assets/`, is always answered with the page, whatever the request accepts: the operation has no other form of errors. Each of these answers has a run as the reference for support, but none an entry in the evidence chain. K01 never answers with the application there: it would look as if there were something.
- **During a halt** the application still opens, because it has to say what is going on.

### 3.2 What a session is

**What K01 stores:**

| Value | Form | For |
|---|---|---|
| Value of the cookie | SHA-256 | Finding the session |
| id_token | Sealed with `k01.data` | Every further token |
| Pseudonym, areas, chosen area, time of the sign-in, id of K02's session | As they are | `getSession`, evidence, signing out |
| Connection that the sign-in named, if any | As it is | `getSession`, for the next sign-in |
| Begin, last use, end; how long K02 waits for the next token. The last use is when K01 asked for the last token that K02 has given | As they are | The end of the session |
| Run of the sign-in | As it is | All entries about the session are in this run |

There is no name, no address and no description of the browser, and no access token.

**Tokens.** With the id_token an instance gets an access token for K01 itself in the chosen area, and exchanges it for the component it is about to call. Both stay in memory. A token for a component never lives longer than the one it comes from, so K01 gets a new one for itself when less than half of its life is left, or when it is older than a tenth of the time that the session may rest ("Rest" below). K01 checks its token against the cut-off list with every request, as every component does with the tokens of its callers. If something it names was revoked, K01 asks for a new one. Three things can go wrong with that, and K01 keeps them apart:

- **K02 gives none any more** (`invalid_grant`, unless its problem is a halt, or a token that is revoked already). The session is over at once, whatever the token that K01 still has would allow.
- **There is no answer**: K02 cannot be reached, fails (5xx), does not answer in time, or says that it cannot at the moment (`temporarily_unavailable`). K02 knows how long K01 waits, so it can notice first that the time is over (`k02.unavailable.deadline`); for K01 that is the same silence (`halted.provider`). Only when the request has left K02 less time than K01 usually waits (5 s), the error is `unavailable.deadline`, because the slow step is then somewhere else. It is the same when K01 cannot ask or cannot note the answer, because K18 or its own database fails. The session stays, and the token that K01 has works until it runs out. The last use does not move, so `unused_until` stays the true end. Without a token that still works the call fails with the error of whoever has failed, such as `halted.provider` or `unavailable.provider`. Going on with the session always needs a new token, so it fails as well.
- **Every other answer** is a fault of the configuration or of K02: K02 does not know K01 (`invalid_client`), its answer cannot be read, or it does not say how long the session waits. K01 hides none of them behind the token that it still has. When another token is due, the request fails with `unavailable.configuration` or `internal.bad_response`, and the log says why. The session stays.

**The reason of K02 is not lost.** K02 answers in the form of OAuth, which has few words, and gives K01 its own problem with it (K02 LLD part 1, 9). K01 keeps the way back to the origin in each of its errors, also in `forbidden.signed_out` and `invalid.sign_in`. So the log of K01 names the code of K02, and of the component behind it if there is one. Nobody outside gets any of that (section 4).

**Nobody waits long.** All requests of a session share one question to K02 in each instance. Whoever has a token that works for another minute does not wait for the question of somebody else, and whoever asks with such a token waits for one second. The question goes on without them, for at most 20 seconds, and its token is for the next request. The minute is the time that K05 has for an answer (K05 LLD 6), the longest work that K01 begins with a token. With less than that somebody waits for the answer like a person without a token, and goes on with the old one only if there is none. Where the operator gives K05 more than a minute, a long answer can still outlive its token. The log has every failure of a question, also when nobody needs its answer any more. After a failure of the second or third kind K01 asks again after ten seconds at the earliest; until then the second kind leaves the token in use, and the third gives the same error. The pause of the second kind holds back nobody who has no token that works, and neither kind holds back somebody who wants to go on with the session.

**During a halt**, of the installation or of the area in which somebody works, everything stops except what 3.3 names: the session itself, the halts, and a new sign-in. A halt by itself ends no session, because K02 revokes no tokens of people for it (K14 LLD 3.6). A session can still run out meanwhile ("Rest" below), but whoever is there can go on with it.

**Rest.** K02 ends a session for which nobody has asked for a token for a time that the operator chooses, 5 to 30 minutes (K02 LLD part 4, 4). K02 says it with every token (`session_idle`, in seconds), and K01 has no value of its own: an answer without it is an error.

- K01 counts from the moment when it asked for the last token, so it is never later than K02. The newest answer counts, for the last use and for the time to wait alike, even if an older one arrives after it. All times of a session are by the clock of the database, also the `now` that the application gets with them. If the operator chooses a shorter time, K01 learns it with the next token; when K02 refuses a token before that, the session is over, whatever K01 has worked out.
- **Somebody who works does not lose their session.** K02 sees tokens and no requests. With a request K01 therefore gets a new token as soon as the one it has is older than a tenth of the time. With 5 minutes that is every 30 seconds, and after the last request the session goes on for at least 4 minutes and 30 seconds. Every instance has tokens of its own, which can only make this more often.
- **A look in between** (`glanceAtSession`) is for the application while the person does nothing. K01 answers from its database, reads the session without changing it, and asks K02 for nothing. It is an operation of its own, so no page can say of another request that it does not count, and none can use this one to keep a session alive. It says until when the session goes on and how many messages wait. Without the cookie of a session it says nothing, like everything else.
- **Going on** (`continueSession`) is for a person who says that they want to. It needs the proof that the application sends it, and always gets a new token, one for each call; if a question is open already, its token is that one. The limit of calls for each person (part 1, 5) counts it before K01 asks K02. If K02 answers after the time is over, that is still in time, because K01 had asked before; but not if somebody has ended the session meanwhile. K01 cannot know whether a person has pressed the button; that the application calls it only then is a rule for the application (LLD 2.1), and its tests check it.
- **During an update** a version of K01 that does not know these times yet works beside the new one on the same database (K18 LLD 6.1). It counts 30 minutes from the last request. The sessions that it begins get these 30 minutes as well, and so do those that were there before, until K01 gets their next token. If K02 has ended one of them earlier, it refuses that token.

**Several areas.** Somebody with several areas works in one of them at a time (I-15); `chooseArea` changes it. K01 gets a token for the chosen area first and needs none for the one before. This works during every halt, also into an area that is halted: by the default rules only somebody who works in an area may release its halt (3.3). The answer says that it is halted, and everything but the halts stays shut there. When K02 does not answer, the person stays where they are. When K02 refuses the token, for example because the person has lost this area since the sign-in, the session is over as with every other refusal, and a new sign-in brings the areas of today. A failure in one area holds back no question for another one. An area that is not one of theirs is refused as `forbidden.denied`, with an entry in the evidence chain that names the person; for that K01 uses their token of the area in which they are. Without a choice it is the first one in alphabetical order, as in K02.

**What is meant for another area** goes nowhere (I-15). One tab can change the area while a page in another one still shows the area before. What somebody writes, searches or decides there must not get into the new one, and the page must not show something of the new one under the name of the old one.

- **The application says it with every request** to `k01.api.v1`: the header `Mycelvion-Area` has the area that the page shows. K01 compares it with the token of this request, after the session and the limits and before anything else. If they differ, the answer is `conflict.area`, no other component hears of the request, and the page looks at its session again. Without the header it is `invalid.request`. No request is sent again by itself.
- **A change in the same moment changes nothing.** The tokens for the components come from the token that K01 has compared.
- **Whoever has no session any more** learns that first (`forbidden.signed_out`).
- **A person's own program** can leave the header out: its token has one area for its whole life, which nobody changes. If it names one, it has to be that of the token. An MCP client names none.
- **Outside of this rule** are the operations that have to work in a wrong area or an unknown one:

| Operations | Why |
|---|---|
| All of `k01.web.v1`: the session and the look at it, going on, `chooseArea`, signing out and in, the pages | They say or change in which area the session is, or need none |
| `listHalts`, `listHaltScopes`, `getHalt`, `orderHalt`, `confirmHalt`, `releaseHalt` | Nothing may keep an order from K14. An order names what it halts itself, the area as well, and K14 and K03 decide with the area of the token (3.3) |

A test goes over all operations of both contracts. A new one of `k01.api.v1` is under the rule, unless somebody adds it to this list.

**Requests from other pages.** The browser sends the cookie along with requests of every page of the same site, so also with those of a page on a sibling host. Even a request that only reads can get a token and so keep a session alive. K01 therefore refuses every request over a session of which the browser says that it comes from another host (`Sec-Fetch-Site: same-site` or `cross-site`). A request that changes something needs in addition the header `Mycelvion-CSRF` with the value `csrf` from `getSession`. K01 derives it from the value of the cookie (HKDF-SHA-256), so it needs no place in the store, and nobody can work out one from the other. K01 also compares `Origin` for it. An address that somebody opens themselves (`none`) is let through, and so is a request without this header: a browser that is too old to send it has only the `Strict` cookie and the proof. All of this is `forbidden.foreign_page`.

**End.** A session ends with the first of these:

| When | How |
|---|---|
| The person signs out | The session is gone when the answer comes. K01 tells K02 at once and, if K02 does not answer, again until it does or its session has run out by itself. This also holds for a session whose time is over already: K01 takes it away and answers `forbidden.signed_out`, so that no token that is still under way can bring it back |
| A page has found the time over and signs out to be sure (`signOut` with `only_if_over`) | Only if the time is over when K01 ends the session: one statement finds that out and ends it. If a token comes at the same time, one of the two waits for the other. If the token was first, the session goes on, nothing changes, and the answer is `conflict.goes_on`. If the end was first, the answer is `forbidden.signed_out` and the token counts no more |
| The person signs in anew in the same browser | The new session replaces the one before. It goes on in the same area if the person still belongs to it, so nobody finds themselves in another one after a fresh sign-in |
| Nobody has used it for the time that the operator has chosen in K02, 30 min at most | Both count from the last token ("Rest" above) |
| 8 h after its begin | However much it is used |
| K02 gives no token any more | The person was suspended, has left or was cut off (K02 LLD part 4, 4) |
| The key `k01.data` itself is halted | When K01 needs the next token: somebody else may have the key. For somebody who works this is within about 7.5 minutes, because K01 opens the session for up to 5 minutes more with the data key that it has, and gets the next token only when half of the life of the last one is over. During every other halt K18 opens the session (3.3) |

K01 writes `k01.session` with `ended` for the first two, with `expired` for the others. A session whose time was over before the person, or the page for them, signed out is `expired` as well: it had ended by time. It looks every minute for sessions whose time is over; nobody can use one in the meantime.

**What follows from an end** is part of the same change in the database: the entry and the message to K02 wait in the outbox until they are taken. K02 gets the message for every end, not only when somebody signs out: a question of K01 can still be under way when the time is over here, and K02 would keep the session for as long as it waits for the next token. If it has ended there already, the message changes nothing. So nobody needs K13 or K02 to sign out, not even during a halt, and nothing is lost. The entry is in the run of the sign-in, but without the token of the person, who may have none any more; `started` in the same run names the person. Tokens that instances of K01 still have in memory are of no use without the session, and run out within 5 minutes.

### 3.3 Halts

People reach K14 only through K01 (K14 LLD 3.2, L14-1). A halt that nobody can end would be the end of the installation, and one that nobody can order would come too late. So the operations with which people see, order, confirm and release halts work **during every halt**, also of the installation, also one of K14 itself, and also when K01 does not know what is halted.

**What works during a halt.** A test calls every operation of both contracts during a halt, so that nothing gets into this list by accident.

| Operations | Why |
|---|---|
| `listHalts`, `listHaltScopes`, `getHalt`, `orderHalt`, `confirmHalt`, `releaseHalt` | They are the way out. They need a token of the person for K14, which is an exception to "everything stops": K02 issues it during a halt (K02 LLD part 1, 7.4), and K03, K13 and K18 do their part (K14 LLD 3.9) |
| `continueSession` | A second person has ten minutes, and the operator can let sessions end after five without use |
| `chooseArea` | Whoever releases the halt of an area has to work in it, and perhaps nobody is there |
| `getSession`, `glanceAtSession`, `signOut` | They need nobody but K01 |
| `signIn`, `signedIn`, and `authorize`, `callback` and `clientKeys` of K02 | The person who can end the halt is perhaps not signed in. K02 knows no halt (K02 LLD part 1, 7.4), but without K13 or K18 it lets nobody sign in; then they get the page `halted.provider` (section 2) |
| `openApplication`, `openConversation`, `openMessages`, `openHalts`, `getAsset` | The application has to say what is going on |

What the customer's IDM pushes goes on as well (section 5). A token that a person gets during a halt opens nothing more than this: every other operation of K01 is stopped before it is used, and so is every other component. K18 opens the sessions during a halt, because the key rule of `k01.data` says so (K18 LLD 4.3). So nothing may be sealed with this key that leads further during a halt than the session does. As soon as K01 keeps something of that kind, such as the address for a web push or access to a connected account, it gets a key purpose of its own, as L01-E4 in [part 2](lld-external.md) says for `k01-front`.

**What everybody may know** is in the session (`halted`): whether the installation, or one of their areas, stands still, everything or only actions, and since when. It comes from the state that K01 follows, so it needs neither a role nor a token. It says neither who has ordered the halt nor why, not even the code of the reason: K14 shows people and texts only to whoever may order or release the halt (K14 LLD 3.2). Halts of single agents, tools and other parts are not there either; whoever uses one learns it then. When K01 has no current state, the scope is `unknown`, and everything counts as halted.

**Who may do what** K14 and K03 decide, not K01. K01 hands the requests on (1.1). This is different from other operations:

- **The time by its clock** (`now`) in every answer, because the application counts down the ten minutes for the second person and the clock of the browser can be wrong.
- **A confirmation and a release are for the halt as the person has seen it.** A halt in observation can come back to `active` under the same ID (K14 LLD 2), and an old page does not know why. So both name the `revision` of the halt on the page. K14 compares it; if it is another one, nothing happens and the person gets `conflict.halt_changed`. The application then reads the halt again and shows what is new: who has agreed to the release meanwhile and with which justification, that a consent has run out, or since when the halt is in force again and why (`since`, `returned`, `release`). It never fetches a revision just for the click: that would say that somebody has seen what they have not.
- **Whether the target of an order is there** (`target_check`). K14 does not know that, and an order with a wrong ID stops nothing. K14 refuses only what cannot be a target of its scope (K14 LLD 2), above all the ID of a registry entry in place of the ID of the tool. K01 asks K02 for an agent by its pseudonym and K04 for a tool by its `subject`, in the name of the person, while K14 already has the order. It waits for them for one second at most, counted from the beginning, and never holds the order back. For everything else, and when they do not answer, it says `not_checked`. `not_found` can also mean that this person may not see the agent or the tool.

**When it does not work,** the person has to know what holds now. So K01 says more here than about other components:

| Code | When | What holds |
|---|---|---|
| `forbidden.denied` | They may not do this, or have no role for halts | Nothing has changed. Never an empty list: that would say that nothing is halted |
| `halted.undecided` | K03 does not decide, or K13 does not take the entry about a refusal | Nothing has changed; a halt stays in force. Ordering can still work, with a role that K14 remembers |
| `halted.keys` at a release | K18 does not sign it | The halt stays in force |
| `halted.keys` at every operation | K18 does not open the session: it does not answer, or K13 has not taken its journal for 15 minutes | Nothing has changed |
| `halted.keys` during a sign-in | K18 does not open what K01 has kept about the sign-in: for the same reasons, or because the key `k01.data` itself is halted and another instance of K01 has still sealed it with the data key that it has | Nobody is signed in. They begin anew; with a halted key it works after five minutes at the latest |
| `forbidden.signed_out` soon after a sign-in | The key `k01.data` itself is halted, and that ends every session that it has sealed (3.2) | Nothing has changed. They sign in again. If that one ends at once as well, they do it once more after five minutes, because K01 seals with the data key that it has for up to that long (K18 LLD 4.1) |
| `halted.halt_state` | K14 has no majority or gives no answer | Nobody can say what is halted, or whether K14 has taken the request. An order can be repeated with the same `Idempotency-Key`; before a second confirmation or release the application reads the halt and shows it |
| `halted.provider`, `unavailable.provider`, `unavailable.configuration` | K02 gives no token (3.2) | Nothing has changed |
| `conflict.same_person`, `conflict.halt_state`, `conflict.halt_changed`, `conflict.halt_limit`, `conflict.idempotency` | As in K14 | Nothing has changed; the application reads the halt again |

**When the evidence chain is away for long,** nobody can order or release a halt through K01 (I-03). K02 issues no token without an entry in it, so only the tokens that K01 still has count, for five minutes at most. When K13 has not taken the journal of K18 for 15 minutes, K18 opens no session any more either (K18 LLD 4.6). Nothing goes on in this time that somebody would have to stop: K14 has halted everything by itself after 30 seconds. What the operator does then is in the [installation guide](../../operations/installation.md), section 4.

**Not there yet:** nobody is told that a halt waits for a second person until they look (K14 L14-6). Whoever ordered or released a halt is a pseudonym, which the application can only compare with that of the person.

## 4. What leaves the installation

**Errors** are problems (RFC 9457) with only `type`, `title`, `status`, `code`, `class` and `retryable`. K01 removes origin, hops and the reference to the evidence entry (ADR-0042). An error of the class `invalid` says in `detail` which field does not fit, because the caller has to correct it, and one of the class `conflict` what is in the way (1.1). No other error has a `detail`. Every denial has the code `k01.forbidden.denied`, whatever its reason is. The three exceptions tell nothing about rights inside the platform: `forbidden.signed_out`, `forbidden.sign_in` and `forbidden.foreign_page`.

**The contracts name** for every operation the errors that can come before anybody looks at what the request is about: 400, 401, 403, 429, 500 and 503, and 502 when K01 may need a new token from K02 first. Operations for strangers have no 401 and no 403 from this. A problem with another status still leaves K01, as from every component (ADR-0042), so a test of the unit compares the contracts with what the server, the admission and the session can answer. An operation that a version does not have yet answers 501; the contract says that once and not for every operation.

**The reference for support** is the run in the header `Mycelvion-Run`. An administrator finds the whole chain with it.

**Pages.** For the paths that a browser opens by itself, an error is a page with the text for the person and the reference. It is in German and in English at the same time, because an error can come before anybody knows which one the person reads. If the address itself is wrong, or a file is not there, the page has a link to where the application begins. This also holds for an address that no contract has, when the browser asks for a page (`Accept` with `text/html`).

**Headers** of every answer: `Content-Security-Policy` with `default-src 'self'`, without inline scripts and with `frame-ancestors 'none'`; `Strict-Transport-Security`; `X-Content-Type-Options: nosniff`; `Referrer-Policy: no-referrer`; `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy: same-origin`.

**Not signed in** is the status 401. It has the header `WWW-Authenticate` with the address of the protected resource metadata (RFC 9728), so that a program finds K02 by itself.

## 5. The outer door

K01 is one process with two listeners. What comes in at one never gets what the other offers:

| | Inner door | Outer door |
|---|---|---|
| Who comes | Components, with a certificate of the installation | Anybody |
| What K01 shows them | Its certificate from K22 | A certificate for its host name, from an authority that browsers and the customer's IDM trust |
| What is there | `requestAgent` and `getAgentRequest` for K06, `k01.internal.v1` for K07 and K17 | `k01.web.v1` with the application, `k01.api.v1`, `/mcp`, and the paths of K02 below |
| Who comes without a proof gets | `forbidden.edge` with an evidence entry, as from every component | `forbidden.signed_out`, without an entry: strangers must not be able to fill the evidence chain |

**Encryption.** The outer door accepts TLS 1.3 with `X25519MLKEM768` and nothing else, not even for public data. The guideline (7.4) allows more, but every request here carries the cookie of a session or a token, and current browsers all have this key exchange.

**The certificate** and its key are in a file that whoever gets certificates for the installation replaces. K01 reads it again every minute. The health report says 14 days before its end that somebody has to do something.

**Addresses of devices** are personal data. K01 needs them for the connection and for nothing else: they are neither in its log nor in the telemetry nor in the evidence chain, and K01 passes none on.

**The way to K02.** K02 has no address outside, but browsers and the customer's IDM need some of its paths. K01 passes them on:

| Path | Who calls it |
|---|---|
| `/v1/authorize` | The browser, after `/sign-in` |
| `/v1/callback/{connection}` | The browser, when it comes from the customer's IDM |
| `/v1/client-keys` | The customer's IDM, to verify the signature of K02 |
| `/scim/v2/…` | The customer's IDM, when it pushes its people and groups (contract `k02.scim.v1`) |

For the first three:

- K02 gets the path, the query and its own cookie `__Host-k02-sign-in`. It gets no other header and no cookie of K01.
- The browser gets the answer of K02 as it is: status, text, `Location`, `Set-Cookie` and `Cache-Control`. K01 decides nothing here.
- When K02 does not answer, the browser gets a page of K01 that says so.

For what the IDM pushes, which goes to another unit of K02, `k02-directory`:

- K02 gets the path, the body, the parameters that the contract names, and the token of the IDM. Only K02 can check this token (K02 LLD part 6, 6.1). K01 only wants to see that there is one, and it logs no value of it.
- The IDM gets the answer of K02 as it is, also a refusal, because K02 writes it for the administrator of the IDM. What K01 itself has to say has the form of RFC 7644 as well. Where the contract has no such answer, it is a problem as in section 4.
- **It also works during a halt,** as K02 does (K02 LLD part 1, 7.4): whoever has left must lose their rights at once.
- Who wants to let in only the addresses of the IDM does so in front of K01, because K01 keeps no addresses of callers.

For browsers and the IDM, K02 therefore has the address of K01. Both read it from the same setting `ISSUER`, so the address for the redirect after a sign-in, `<ISSUER>/signed-in`, needs no setting of its own.

## 6. Deviations

What the design foresees and K01 cannot do yet:

| Difference | Why | Until |
|---|---|---|
| The outer door shows only a certificate that is signed with ML-DSA. Browsers do not accept one yet; whether an IDM that pushes its people does has to be asked before it is connected | Go 1.27 decides for a whole process whether classical signatures are allowed. PostgreSQL accepts the connection of a process only when they are not, and K01 keeps its sessions there. Whatever shows them an ES256 certificate must therefore be **another process, one without a database**: today a TLS proxy of the operator in front of the outer door. It has the certificate for the host name and reaches the door with TLS 1.3 and X25519MLKEM768; the certificate of the door is then from an authority of the operator, which the proxy trusts. The proxy sees cookies and tokens, so it needs the same protection as K01. It adds no address of a device, neither in a header nor in a log that leaves it | Go 1.28. Then K01 shows an ES256 certificate itself, as a registered exception for this one listener (guideline 7.6) |
| The key of this certificate is in a file and not in K18 (`k01.edge-tls`) | K18 signs with this key, but nothing obtains a certificate for it yet | K01 signs its handshakes with K18 |
| Messages reach people only in the web application. A message for Teams or mail is refused with `unavailable.not_built`, and K01 chooses no other channel for it (part 1, 5.1) | The unit `k01-teams` is not there yet, and K11 has no connector that sends mail | Each of them is there |
