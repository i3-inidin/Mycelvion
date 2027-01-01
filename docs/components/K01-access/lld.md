# K01 Access: low-level design

| | |
|---|---|
| **Status** | Draft |
| **HLD** | [hld.md](hld.md) |
| **Part 2** | [lld-external.md](lld-external.md): outward-facing agents, identity levels E0 to E2, external agents (ADR-0027) |
| **Part 3** | [lld-voice.md](lld-voice.md): phone agent through a connected telephony provider (ADR-0029, stage 4) |
| **Part 4** | [lld-edge.md](lld-edge.md): callers from outside, sign-in and sessions of the web application, what leaves the installation |
| **Contracts** | [`k01-api.openapi.yaml`](../../../contracts/k01-api.openapi.yaml), [`k01-web.openapi.yaml`](../../../contracts/k01-web.openapi.yaml), [`k01-internal.openapi.yaml`](../../../contracts/k01-internal.openapi.yaml), [`k01-errors.yaml`](../../../contracts/k01-errors.yaml), [`k01-mcp-tools.json`](../../../contracts/k01-mcp-tools.json); evidence types `k01.*` in [`k13-event-types.yaml`](../../../contracts/k13-event-types.yaml) |

---

## 1. Building blocks

```mermaid
flowchart LR
  B[Browser] -- session cookie --> BFF[Web BFF<br/>Go]
  T[Microsoft Teams] -- Teams activities --> TA[Teams adapter<br/>TypeScript]
  M[MCP clients, agents] -- MCP Streamable HTTP, OAuth --> MCP[MCP server<br/>Go]
  R[REST clients] -- OAuth, DPoP --> API[REST gateway<br/>Go]
  BFF & TA & MCP & API --> CORE[Channel core<br/>token exchange, purpose, run]
  CORE --> K02[K02] & K05[K05] & K09[K09] & K16[K16] & K03[K03] & K17[K17]
  CORE --> K04[K04 directory] & K06[K06 sessions] & K11[K11 referrals]
  BFF --> S[(Sessions<br/>PostgreSQL)]
```

| Building block | Task | Technology |
|---|---|---|
| Web frontend | Single-page app: chat, sources, status, conversations, delegations, own data, administration views | TypeScript, React; static files served by the BFF |
| Web BFF | Sign-in (code flow with PKCE and DPoP at K02), session, API for the frontend | Go |
| Teams adapter | Receives Teams activities, SSO token exchange, renders answers as Adaptive Cards | TypeScript, Teams SDK |
| MCP server | Tools `ask`, `search`, `cite`; OAuth resource server | Go; official MCP Go SDK (to be checked at implementation) |
| REST gateway | Public API `k01.api.v1` | Go |
| Channel core | Shared library: token exchange per audience, purpose, run ID, `traceparent`, uniform errors | Go |
| Session store | Sessions with references to K02 tokens (encrypted) | PostgreSQL |
| Message queue | What people are to be told, until they have it (5.1) | Go, PostgreSQL |

All Go parts are one program, the unit `k01-access`. The web frontend is a unit of its own, `k01-web`, but it runs in the browser: its files are in the image of `k01-access`, which gives them out. The Teams adapter is the unit `k01-teams`.

---

## 2. Channels

### 2.1 Web

1. The browser opens the app. Without a session the app leads to K01 `/sign-in`, and K01 to K02 `/v1/authorize` (code flow, pushed request, PKCE, `dpop_jkt`).
2. K02 federates to the customer's IDM; the BFF receives the code and exchanges it (K02 LLD part 4).
3. The BFF creates a session (random 256-bit ID in an HTTP-only, Secure, SameSite=Strict cookie, idle 30 min or what the operator has chosen in K02, absolute 8 h) and stores K02's id_token sealed. [Part 4](lld-edge.md), 2 and 3, has the details.
4. For each frontend call, the channel core exchanges the session's token for one with the needed audience (`k05`, `k09`, …), adds `Mycelvion-Purpose` (from the view: `answer-question`, `personal-memory`, `audit`, …) and a new `Mycelvion-Run`.
5. Sign-out deletes the session and its tokens and tells K02, which drops the person's session token from its session store; interactive plans of that person can then no longer use On-Behalf-Of (K02 LLD 5.6).
6. A 401 says that the time of the session is over now, not that it stays over. K01 may have asked K02 for a token before the end, for a question or for a wish to go on in another tab. Its answer lets the session go on although the time was over meanwhile, unless somebody has ended the session. K01 waits 20 seconds for it at most, and asks a second time only if the person has just changed the area. It takes away sessions whose time is over once a minute, so the page cannot rely on that. A question that has its token already asks for no other one, however long its answer takes. A page that wants to be sure signs out with `only_if_over`. After 401 the session is gone and nothing brings it back; after 409 (`conflict.goes_on`) it goes on, for example in another tab, and the page looks at the session again. It does so after 403 (`forbidden.foreign_page`) as well: the person has signed in anew in another tab, so the page has the proof of the session before, and has ended nothing ([part 4](lld-edge.md), 3, "End").

The app uses `k01.web.v1` for its session and `k01.api.v1` for everything a person's program can do as well.

**The application** (`k01-web`):

- **Entry.** It asks for its session first. Without one it leads the person to the sign-in by itself, but only once: if they come back without a session, for example because their browser refuses cookies, they get a page that says so. Whoever has signed out gets a page too, which reminds them of the session at their IDM.
- **The connection of a link.** A link can name the connection to an IDM over which somebody is to sign in (part 4, 2). The application takes it out of the address at once and keeps it in the tab until there is a session; every sign-in from this tab goes over it until then, also after one that has failed. After that the tab only keeps the connection that K01 names in the session, for the next time, and none if K01 names none: the person can have taken another way than the link. If the browser keeps nothing for the tab, people can still sign in; the application only leads nobody to the sign-in by itself then, because it could not notice a circle. If a sign-in after a link leads to no session, the page says that a link has chosen the way, and offers another one: over the connection that the person has used in this tab before, or else over the first one. A link changes nothing for somebody who is signed in.
- **Questions.** One at a time. The application says what the assistant is doing and shows every part of an answer as soon as K05 has checked it, but only the event `done` is the answer: without it, nothing is left of what was there before (K05 LLD 2.6). What the person has written stays theirs until the question is settled. If they stop it, if something does not work, or if the assistant could not find out, it is back in the field.
- **Answers.** Every one has the notice that an AI has made it (hard limit H-04), its status and what that means, at every part the numbers of its sources, and its entry in the evidence chain. A source shows its status, its last change, the end of its validity and the passage. Only addresses with `http` or `https` become links, here and in messages, and never one of the sign-in of this installation (`/sign-in`): K01 would take the click for a wish of the person and replace their session, over a connection that somebody else has chosen. That the assistant abstains and that it could not find out are two different things, and each has its reason in words. The same goes for sources that did not respond or say something else, and for what the person wants to be remembered. How many parts of an answer and how many contradicting sources were removed later or are held back for now, each has a sentence with its number (K05 LLD 3.4); an answer never just gets shorter.
- **Messages** (5.1) have a page of their own (`/messages`). The application gets them when somebody comes in and when they open this page. In between it only learns how many there are ("The end of the session" below), and the page offers to show them anew when the number has changed. Beside the way to the page stands how many the person has not seen, here and in other areas, as K01 has counted them; of other areas nothing else is shown. Tasks, incidents and requests get the words of the application, with the ID by which somebody can ask about them.
- **Seen** is a message only when the person says so, one by one or all that are shown, and K01 has noted it. If that does not work, it stays new. Messages that K01 could not read are an error, on the page and beside the way to it, and never look like none. If a part of a message is missing, the message says so, and nobody can have seen it.
- **What stands still** everybody reads at the top of every page, without a role: whether everything or one of their areas is halted, whether that is everything there or only actions, and since when (`halted` in the session, part 4, 3.3). That nobody knows what is halted has its own words. The application learns it with every look at the session, so within a minute; at once when K01 refuses something with 503; and three seconds after the person has done something with a halt.
- **Halts** (part 4, 3.3) have a page of their own (`/halts`), which needs nothing but the session and K14: it opens when the messages and the assistant do not work. It shows the halts that the person may order or end, first those that wait for a second person, then those in force, those under observation, and at last those that are over. It never says that these are all, or that nothing is halted. No halts, no role for halts and no knowledge about halts each have their own words; when a look does not work, the halts from before stay, with their time and the note that it can be different now. If K14 deletes the halt after which the list was to go on, the application reads the list once more from the beginning. A halt says what it stops **now**: nothing while it waits, only actions during an observation. All times are by the clock of K01. A look needs a token and so lets the session go on; the page therefore looks when the person wants it, and by itself only once when the time for a second person is over.
- **Halting something** (K14 LLD 3.2) is one form and one button, because it has to be fast: what, everything or only actions (everything is chosen before), and why. Above the button stands what the order will do. If K01 cannot say what the person may halt, the form offers everything, and K14 decides. A name is only checked for the form that its scope has: the ID of a registry entry, or a name with a version, would stop nothing. The area is the one in which the person works. If the same halt of the installation waits for a second person already, the form says so. An order that was sent without an answer goes out again only when the person wants it, with the same `Idempotency-Key` as long as nothing in it has changed. After it the page says whether the halt is in force, waits, or has confirmed the one of somebody else, and also when what is halted was not found (`target_check`) or nobody has checked it.
- **A page of another area.** K03 decides by the area of the session, and a page can show another one: a second window has changed the area, and the page has not heard of it. So when K01 refuses an order, a confirmation or a consent, the application looks at the session before it says anything. If the area is another one, it does not say that the person has no right. It says in which area they are, keeps the page with everything that they have entered, and offers to go back to the area of the page (`chooseArea`, which works during every halt) or to go on in the other one. Nothing is sent again by itself. Until they have decided, questions wait, and the application begins anew for the other area only when they leave the page. If the look gets no answer, the refusal stays what it is.
- **Confirming and ending a halt.** The page offers it only to somebody who may do it and has not done their part yet; K14 decides. Before somebody ends a halt they read that actions stay stopped during the observation and what brings the halt back, and as the second person also why the first one has agreed. Both go out with the `revision` of the halt on the page (part 4, 3.3), never with one that the application fetches for the click. If the halt has changed since, nothing happens: the application reads it again and shows how it is now, since when it is in force and what has brought it back, and the form is closed, so the person reads it and decides anew. The page shows every consent of a first person with its reason, also one that has come meanwhile, and says when one has lapsed. Such a consent is a new state of the halt (K14 LLD 3.4): whoever still sees the one before is refused, and reads who has agreed and why before they decide anew. K14 takes a repeated confirmation, but it refuses a second consent of the same person, also when the first one has arrived. So after a lost answer the application sends neither again: it reads the halt, looks for the pseudonym of the person, and says that it has worked, that nothing has come of it, or that it is not certain. It is also not certain when the halt is in another state by then: one that has come back does not show any more that somebody had agreed to its end.
- **The end of the session.** While the person does nothing, the application looks at the session every minute with `glanceAtSession`, which lets no session live longer (part 4, 3). Two minutes before the end it tells the person when the session ends and what goes with it, and from then on it looks every ten seconds. One button goes on with the session; typing and reading do not, because K01 does not see them. An end that cannot be moved has no button. The title of the tab says it too, for people who are in another window. The time follows the clock of K01. While K01 works on the wish to go on, nothing but its answer ends the session on the page, or the 30 seconds that the application waits for one; if the time is over meanwhile, nothing can be seen. The tab tells the other ones when it begins and when it has the answer, and the same holds for them. When everything can be seen again, the person is where they were before.
- **After the end** the page has nothing of the session any more, and neither has the memory of the tab: questions, answers, messages, and what was written and not sent. It is not kept anywhere for later, because the next person at the device could find it; the warning says so before. The other tabs hear that something has changed, also after a sign-in, and ask K01 themselves; what they hear during a look leads to another one. A page that says that nobody is signed in opens the new session then, but does not lead to a sign-in because of what another tab says. There is one exception: the application has found a new session, begins anew for it, and this one is gone by then. If the time is over and K01 has not said yet whether the session is, nothing can be seen. If K01 knows of no session, it is over at once; without an answer about it, for example because a device that has just woken up has no connection yet, it counts as over after five seconds. **When the page says that a session has ended, it has ended.** A question can still be under way at K01, and its token would let the session go on. So the application signs out at K01 with `only_if_over` (6) before it says so, and the end in one tab is the end in all. If the session goes on, for example because a question in another tab has just got its token, the application ends nothing and opens the session again; what was on this page before is gone. If a person signs out and that does not work, K01 may have ended the session all the same. The application asks K01 at once and every ten seconds, says until then that it is not known, and says that the person is still signed in only when K01 has named the session again; meanwhile nothing goes out that belongs to an area. If K01 does not confirm the end, the page says that too. It tries again in the same way when the connection or the person is back, when another tab has news, or when the person presses the button for it. Until K01 confirms it, closing the browser only helps if the browser does not open the last pages again when it starts, because such a browser can keep the cookie; the page says so. If the session belongs to somebody else or to another area meanwhile, the application begins anew. If the same person has signed in anew for the same area before the page has looked, the page just goes on.
- **Coming back.** A look also happens at once when somebody goes back to the window, the tab or the page, and when the device has a connection again. The timers stand still while a device sleeps, so the time may be over by then; what is on the page is hidden before the application asks.
- **Several areas.** Whoever has more than one sees in which they work, and can go to another one (`chooseArea`, part 4, 3). Before that the application says what goes with the change: the conversation, the messages, and what is written and not sent, in every tab, because all of it belongs to the area before (I-15). Then it begins anew. If the change does not work, everything stays, and the application says in which area the person still is. If no answer comes, or none that the application understands, K01 may have changed the area all the same. The application says then that this is not known, and asks K01 at once and every ten seconds until it knows. If the area has changed, it begins anew; if not, it says that the person has stayed. As long as the area is not known, no question goes out and no conversation begins, because K01 takes both for the area of now, and areas would mix (I-15). This also holds while K01 works on the change, and in the other tabs from the moment at which they hear of one until K01 has named the area. The question waits, the application says why, and the person can stop it and has their words back. It goes out when the person is still in the area, and never into another one. What was sent before is shown as always. Every request to `k01.api.v1`, except those about halts, says besides for which area it is meant, namely the one that the page shows (part 4, 3.2). If K01 refuses it because the session is in another one by now, the application looks at the session at once and sends nothing again by itself. If something is paused, the application offers another area as well, unless everything is halted. It does not say that only this area is paused, because an error does not tell how far a halt reaches, and what the session says about it can be a minute old. The choice says which areas are halted; a person can still go there, because whoever ends the halt of an area has to work in it. While K01 works on the change, the same holds as for the wish to go on.
- **The age of a number.** If a look does not work, the number of messages stays and says from when it is. It never becomes "none". K01 counts from its own store, so a look that follows a failure can name the number although the messages themselves cannot be read.
- **Pages.** The conversation stays as it is while another page is open, also a question in work. It ends with the session, or when the person closes the application. Whoever opens a page goes on at its heading.
- **Texts of others** (questions, answers, sources, messages) are shown as text and never as HTML. Only of a message somebody knows the language; for the rest the page says that nobody does, so that a screen reader does not read them in the wrong one.
- **Errors.** The code of an error leads to its text in K01's catalogue (`person_message`, ADR-0042). The application adds texts of its own. Three are about the page: no answer came; the page belongs to a session before the last sign-in; or this page and K01 do not understand each other. Loading the page again solves the last two. Four are about halts, where people have to know more exactly what holds: nobody can say what is halted; nobody can decide who may do what; the halt has changed meanwhile; and there are too many of them. With the text comes the run as the reference for support, and nothing else that K01 said. An error never looks like an empty result, and the application sends nothing a second time by itself, except to end a session of which nobody has confirmed the end.
- **Its own faults.** After one it stops and says so, because nobody knows what the page still shows rightly.
- **Languages.** German and English, after the setting of the browser; everybody else gets English.
- **Accessibility.** WCAG 2.2, level AA.
- **Browsers.** The current and the previous major version of Chrome, Edge, Firefox and Safari.
- **Licence.** Every page has the version, the address of the source code (AGPL-3.0, section 13) and the licences of everything in the script.

**Administration views** (role-dependent): areas and mappings, policies, registry and admissions, budgets, legal holds, and **Features** for members of `feature-admins` (operator feature switches, ADR-0028, K18 LLD part 2, 4.3): the activation warning as a full page, the phrase field without prefill or paste, the confirm button disabled until every field is filled.

**Security headers:** CSP `default-src 'self'` without inline scripts, HSTS, `frame-ancestors 'none'` (the Teams tab is a separate origin allow-list), CSRF token on state-changing requests.

### 2.2 Teams

- The Teams app (manifest per installation) uses **single sign-on**: Teams supplies an Entra ID token for the app; the adapter passes it to K02 as `subject_token` (K02 LLD 5.2) and receives the person's access token.
- The adapter accepts activities only from the customer's tenant (tenant ID pinned) and validates Microsoft's activity signatures.
- Questions go to K05 with channel `teams`; answers are rendered as Adaptive Cards with claims, sources (links into the source systems) and status; abstentions are shown with their reason class.
- Feedback buttons on each answer go to K05 feedback.
- Proactive messages (e.g. delegation review due, K02 event) are sent through the same adapter.

### 2.3 MCP

- Endpoint `/mcp` with Streamable HTTP transport (MCP 2025-11-25).
- **Authorization:** K01 publishes protected resource metadata (RFC 9728) naming K02 as authorization server. Clients obtain tokens with audience `k01` (part 4, 1) via code flow with PKCE. The MCP server serves people's own clients; tokens with an agent in the actor chain are refused, because agents use single-use step tokens addressed to the crossing itself (agents ask K05 through an assistant step, K02 LLD part 2, 4.1). Dynamic client registration is off by default; clients are registered by an administrator with a **client class**: `person_client` (a program the person drives, e.g. a script or an IDE) or `ai_client` (an AI application that plans and calls tools itself, e.g. a desktop assistant). Tokens of an `ai_client` carry an `act` claim with the client's agent identity, get read-only tools only (`ask`, `search`, `cite`), and the client is listed in K04 like an agent (kind `agent`, origin `external`), so that it is visible, reviewable and can be stopped by K14.
- **Tools** ([`k01-mcp-tools.json`](../../../contracts/k01-mcp-tools.json)):

| Tool | Calls | Scope needed |
|---|---|---|
| `ask` | K05 question in a new or given conversation | `read:knowledge` |
| `search` | K09 retrieval, returns passages with citations | `read:knowledge` |
| `cite` | K09 passage by ID | `read:knowledge` |
| `request` | Inbound request to a person's agent (2.6) | none of the caller's; the receiving person's inbound order decides |

- K01 exchanges the incoming token as an **intermediary** (K02 LLD 5.4): the outgoing token names K01's MCP server in the `act` chain, lives ≤ 5 min, and never exceeds the incoming scope.
- Tool results carry passages as untrusted content; K01 adds no instructions to them.

### 2.4 REST

`k01.api.v1` exposes the same functions as the web app for programs: ask (one answer, or the events of K05 as a stream), own conversations, feedback on own answers, search, cite, own delegations and their reviews, own budget, own memory, own data requests, reports about agents and tools, incidents and obligations, and the agent functions of 2.7 (personal instance, tasks with their plans, referrals, standing orders, order keys, inbox, activity, agent directory). OAuth with DPoP; tokens with audience `k01` (part 4, 1).

### 2.5 Slack (stage 2) and A2A (stage 3)

Slack follows the Teams adapter pattern (Slack app, sign-in via the customer IDM, tokens through K02). A2A comes in stage 3, together with agent-to-agent calls between platform agents (K06 L06-2) and the agent endpoint of the external entry (part 2, 2); until then agents reach other agents through MCP `request` and REST (2.6). A2A exposes the assistant as an A2A agent card with the same tools as MCP. Both are adapters on the channel core; no new rules.

---

### 2.6 Inbound agent requests and disclosure (ADR-0022)

- **Inbound:** people and platform agents ask a person's agent through MCP `request`, `POST /api/v1/agents/{agent}/requests` or, from stage 3, A2A. K01 records `t.request`, asks K02 for the person's inbound order and hands a covered request to K06 (mandate `agent_request`); otherwise it puts it into the person's inbox (3). The caller's token gives the request no rights; platform agents send it with a `disclose` step token (target `k01:agent/<agent>`), because the request text leaves their person. Registered partners (ADR-0027) are the only outside agents; they use the external entry ([part 2](lld-external.md)) and appear in inbound rules as kind `partner`.
- **Disclosure crossing:** answers to inbound requests leave only through K01 with a `disclose` step token of the receiving agent's plan. K01 consumes it once, compares the answer's data classes and sources with the step's `disclose` scopes, releases the covered part to the requester only, and writes `t.step` and `t.request` (`answered`, what was disclosed). For `<kind>/requester` scopes it also checks that each item's subject is the requester (ADR-0023, K02 LLD part 2, 4.2).
- **Group requests:** a person may send one request to several listed agents at once (e.g. "who of the team can take a shift on Friday?"). K01 fans it out as one inbound request per agent; the sending agent needs one `disclose` step per fan-out (target `k01:group/<group>`), and each receiving agent answers under its own inbound order. Answers are collected for the sender only.
- **AI notice:** every message an agent sends to a person through K01 is labelled as coming from an AI agent, with the agent's name and its responsible person (EU AI Act Art. 50(1), ADR-0026).
- **Organisational agents** (ADR-0025): K01 accepts a person's task or request for one only if the person is on its service account's user list, and releases its answers about people only under `<kind>/requester` scopes.
- External agents are requesters only; they never receive step tokens or act inside the platform. Website visitors, callers, consumers' and partners' agents reach front agents through the separate external entry ([part 2](lld-external.md)).
- **Delivery to the principal:** results of an agent for its own person (e.g. the 8:00 summary) arrive with a `deliver` step token, target `k01:principal` (K02 LLD part 2, 4.3). K01 consumes it once, posts the content as plain text with links shown in full into the principal's own conversation, Teams chat or web inbox, never to anyone else, and writes `t.step`.


### 2.7 Personal assistant and agent tasks

- **Personal assistant.** One agent definition, admitted once in K04 with `personal: true`, serves everyone of the area through a **personal instance** per person: a K02 deployment with `person` and a `handle` (K02 LLD 3.2). A person activates their instance in K01 (`PUT /api/v1/me/assistant`) without a new admission; delegations of that person to the definition apply to their instance only. The person decides whether the instance is listed in the agent directory; inbound requests address it by its handle.
- **Questions and tasks.** In the chat, questions go to K05 as before. When the person gives a task ("find a slot with Anna", "summarise my mail every morning"), K01 starts an interactive K06 session of the person's instance (`POST /api/v1/me/tasks`) under the person's delegation; the plan, the agent's questions and approvals appear in the same conversation. Standing orders are signed in K01 and fire in K06 without K01.
- **Results** come back as the session's answer, or for scheduled runs through a `deliver` step (2.6). Drafts the person must approve (e.g. a reply to a customer) are delivered, approved in K01, and sent by a new session that holds only the approved text (K06 LLD 2.2).
- **Referrals** (K11 3.4) for which the person is an eligible approver appear in K01; the decision goes to K11 with a justification. A person never decides a referral of their own declaration (I-06).

---

## 3. Self-service views

| View | Function | Backend |
|---|---|---|
| Delegations | Create, review, revoke own delegations to agents (only for oneself, K02 LLD 5.5); each change asks for a fresh sign-in at the IDM (at most 5 minutes); all due reviews are confirmed or ended together in one fresh sign-in; shows the IDM's capability class | K02 |
| Task plans | Shows the agent's plan in interactive sessions before a step that writes or leaves the person's own data, the state of each step, and what failed after a second failure | K02, K06 |
| Standing orders | Create, sign, list and revoke own standing orders: content in plain words, own resources only, schedule or inbound rule (requesters, disclosure scopes, daily limit), expiry (at most 90 days), delivery; signing with the passkey after a fresh sign-in (K02 LLD part 2, 6) | K02, K06 |
| Order key | Enrol and revoke the person's order key: WebAuthn registration of a passkey on the device; the K18 half is created by K02 | K02 |
| Inbound requests | Inbox of requests to the person's agents that no inbound order covers (accept or decline); log of every answered request with what was disclosed to whom | K01, K02, K06 |
| My agents | Agents the person owns or is responsible for; reviews; the personal instance (2.7) | K02 |
| My agents' activity | What the person's agents did: plans, steps, standing order fires and answered inbound requests where the person is principal, from K02 plans and K13 entries, under purpose `personal-memory`; no administrator sees this view | K02, K13 |
| Referrals | Declarations referred to the person as approver; confirm or reject with a justification | K11 |
| Unresolved actions | Actions of the person's agents, or of a tool they answer for, of which nobody knows whether they took place; the person looks it up in the target system and says so (ADR-0034) | K11 |
| Messages | What the platform has to tell the person (5.1), and in which other areas something waits | K01 |
| My budget | Own consumption against budgets | K16 |
| My data | Request access, erasure, rectification or objection; read what each component has, and the proof; see, add, change and delete personal memory | K17, K12 |
| Reports and incidents | Report what an agent or a tool has done, or that something is wrong with a component of the platform; for those who answer for it: incidents, their acknowledgement and end, new tests for an agent, and what has to be done until when | K21 |
| Explanations | Why was something denied? Only via K17 (own case) or for reviewers | K03 |
| Halts | See, order, confirm and release them, for whoever may (part 4, 3.3); it works when everything else is halted | K14 |
| Administration | Policy sets, catalogues, sources, routing rules, budgets, for authorised roles | K03, K09, K10, K16 |

Administration functions show only what the person may do; every action still goes through the owning component's checks.

---

## 4. Pilot mode (K17)

If the installation is in pilot mode, K01 shows a banner, limits access to pilot groups (via K03 policy), and offers the AI fact sheet from K17 on every page.

---

## 5. Operations

| Item | Value |
|---|---|
| Instances | 2–3 per deployment |
| Overhead target | p95 ≤ 50 ms added to downstream calls |
| Rate limits | Per person and per client: 60 questions/min, 600 API calls/min (configurable) |
| Accessibility | WCAG 2.2 AA; automated checks in CI, manual audit before release |
| Languages | German and English UI |

### 5.1 Messages to people

Everything that the platform wants to tell a person goes through one queue in K01. Whoever has a message hands it over and is done with it.

| Kind | From | What the person reads |
|---|---|---|
| `message` | K07, steps `notify` and `campaign` (K07 LLD 5.1) | The text of the workflow in their language, and its link shown in full |
| `task` | K07 | That a task waits, with its title |
| `incident` | K21, event `k21.incident.consequence` with the consequence `notify` | That there is an incident about something for which they answer, and how severe it is |
| `data_request` | K17, events `k17.request.completed` and `k17.request.rejected` | That their request about their own data has ended, and how |

K07 hands over with `sendMessages` (contract `k01.internal.v1`), up to 500 people at a time. K17 and K21 need no call: K01 follows their events, so nothing is lost while it does not run.

- **K01 does not decide.** The sender says who gets a message. K01 knows neither groups nor rights, and asks nobody again. That is why a message says so little: what it is about has an operation of its own, and the component that answers there decides whether the person may see it.
- **Areas (I-15).** A message belongs to the area of what it is about. People get it when they work in this area; anywhere else they see only how many wait there. A message about the person's own data belongs to no area.
- **Web.** The application asks for the messages (`myMessages`). One counts as delivered when it was in an answer, and as expired when its `until` passes without that. K01 sends nothing, so it has nothing to repeat.
- **Teams and mail.** Each has a queue that sends: Teams proactive messages within Microsoft's limits per app, mail through K11 `mail.send` in batches. What fails comes again with growing pauses until `until`. Who names a channel gets this one or an error, never another one. `any` leaves the choice to K01, and that is the web.
- **Rate.** Every recipient has a time from which the message is theirs. With `rate_per_minute` these times lie apart, and the messages of one run follow each other. So a campaign keeps its rate however many calls it takes.
- **Taking back.** `withdrawMessages` ends a message for everybody who does not have it yet. A notice about a task also goes from the messages of those who have it.
- **Incidents.** K21 names the people who answer for the agent or tool. When it says that operations have to know too, K01 asks K02 who has the role `incident-admins` in the area of the incident (`listGroupMembers`). A new notice about the same incident takes the place of the older one, and the end of the incident takes it back. If nobody can be found who has to know, or the incident has no area, the health report says so until the incident is closed (`people to tell`).
- **Requests.** After a completed erasure there is nobody to tell.
- **Notices** from events can be found for 90 days. They have the name of their event, so an event that comes twice tells nobody twice.
- **People who have left** (event `k02.person.deprovisioned`): what waits for them is undeliverable, and so is what comes later. K01 remembers who has left until they come back, for at most 90 days: no workflow runs longer. Whoever is only suspended keeps what waits.
- **Numbers, not names.** The sender learns for how many people a message is where (`getMessages`), and never for whom. That a person has seen a message is only for themselves.
- **Texts** come from the definition of a workflow, never from an agent (K07 LLD 2.1). K01 seals them with `k01.data` and shows them as plain text.
- **End.** A message goes 30 days after its `until`. If a legal hold keeps what K01 has about a recipient, their part stays (K17 LLD 3.1).
- **Evidence.** K07, K17 and K21 have written what has happened before K01 hears of it. K01 adds nothing: when somebody reads their messages is not for the evidence chain.

### 5.2 Data of people

K01 keeps two things with the pseudonym of a person, and answers for them to K17 (K17 LLD 2 and 3.2):

| Request | Sessions | Messages |
|---|---|---|
| Access | When the person signed in, over which connection if the sign-in named one, their areas, the last use and the end | Each one with its text in all languages, when it was delivered and when seen |
| Erasure | All of them end as if the person had signed out (part 4, 3) | The pseudonym is removed. What was not delivered yet is undeliverable; numbers stay. When nobody is left for whom a message is, its words go in the same transaction |
| Rectification, objection | The controller decides: they say what has happened, so there is nothing that K01 could correct | The same |

- K17 gets the data with `exportRecords`. It has neither the id_token nor anything of the cookie: whoever has these can act as the person.
- That there was a session stays in the evidence chain, which K13 answers for. So a legal hold keeps no session from ending.
- **The words of a message can name somebody.** With the last recipient who has a pseudonym go the sealed texts, link and title with their wrapped key, the outcome of a request, the workflow, the task, and the hash by which K01 recognises a repeat. What stays says nothing about a person: sender, kind, area, run, times and numbers. As long as somebody else can read the message, it stays as it is, because it is theirs too.
- **That somebody has left** (5.1) K01 notes with nothing but the pseudonym, and it goes after 90 days, not with an erasure: without it a late message would bring the pseudonym back. K02 keeps the pseudonym too, and after the erasure it leads to nobody.
- The counts for the limits (part 4, 1) have the pseudonym for a minute and go by themselves. They are in no answer.

---

## 6. Failure cases

| Failure | Behaviour |
|---|---|
| K02 down | No new sign-ins; existing sessions work until tokens can no longer be exchanged, then a clear message |
| K05 down or halted | "Assistant unavailable" (not an empty answer) |
| Teams service issues | Web stays available; the adapter retries delivery per Teams guidance |
| Halt by K14 | Banner with the scope of the halt; affected functions disabled |

---

## 7. Security

- No tokens or session IDs in logs; no content in logs.
- Uniform error pages; denial reasons are never shown (only abstention classes and halts). What an error may say outside is in part 4, 4.
- File uploads are not accepted in stage 1 (knowledge enters only through K09 sources). From stage 2 a person may hand a file to one agent session: it is a single-use input of that session only, marked untrusted (it sets `untrusted_input`, K06 LLD 4), scanned like mail attachments, never indexed or stored after the session.
- Dependency allow-list for the frontend; SBOM; no CDN.

---

## 8. Tests

End-to-end tests per channel (web, Teams test tenant, MCP conformance against the reference client, REST contract tests); accessibility checks; security tests (CSRF, CSP, session fixation, token leakage, WebAuthn challenge bound to the order content, signing refused with a stale sign-in); the same question through all channels gives the same answer and the same evidence.

---

## 9. Open points

| No. | Point | Proposal |
|---|---|---|
| L01-1 | Teams SDK choice (Teams SDK or Microsoft 365 Agents SDK) | Check at implementation; adapter interface stays the same |
| L01-2 | MCP dynamic client registration | Off by default; enable per installation only with K03 policy for registered client types |
| L01-3 | Passkeys | Sign-in passkeys only via the IDM (Keycloak or the customer's). The order key passkey is a separate WebAuthn credential that only signs standing orders; K01 runs the browser ceremony, K02 stores the public key; it never authenticates a session |
| L01-4 | People's own programs and MCP clients cannot get a token yet: K02 is the OpenID provider of K01's units only, and its tokens are bound to an ML-DSA-65 key, which common clients do not have | Decide with K02: registration of clients with their class (2.3), and either a small companion program that holds the key on the person's device, or a registered exception (guideline 7.6) |
