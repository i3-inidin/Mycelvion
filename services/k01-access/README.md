# k01-access

## Purpose

Lets people and their programs into the platform: the web application, MCP clients and the REST interface. It is the only unit they can reach. Design: [HLD](../../docs/components/K01-access/hld.md), [LLD](../../docs/components/K01-access/lld.md), sign-in, sessions and the outer door in its [part 4](../../docs/components/K01-access/lld-edge.md).

Built so far:

- the web application of the unit [`k01-web`](../k01-web/README.md), which it gives out;
- the two doors: one for components of the platform, one for everybody outside;
- the way of browsers and of the customer's IDM to K02, also when the IDM pushes its people and groups;
- errors that tell somebody outside what they can do, and nothing about the inside;
- the sign-in over K02, which begins a session;
- requests over a session, with an access token for the area in which the person works;
- conversations with the assistant, questions with their answers in one piece or as a stream, feedback, search and passages: K05 and K09 answer, K01 hands on;
- what belongs to a person, or what they answer for: memory, budgets, requests about their own data, referrals, unresolved actions, the directory of agents, reports, incidents and obligations. The component that keeps it answers, K01 hands on;
- halts: people see, order, confirm and release them, and K14 decides and acts; this works during every halt, with the session and a new sign-in;
- the end of a session: the person signs out or signs in anew, nobody uses it, or K02 gives no token any more;
- messages to people: a component hands them over, and the web application shows them to everybody whom they are for;
- notices about incidents and about the end of requests about one's own data, which follow from events of K21 and K17;
- requests of people about what K01 itself has about them: their sessions and messages.

What is not there yet: access tokens of people's own programs; messages over Teams and mail (LLD 5.1); and the other operations of `k01.api.v1` (delegations, the personal assistant with its tasks, standing orders, order keys, requests between agents, activity).

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k01.api.v1` | 0.18 | provided at both doors: outside for people, inside for K06. Built are the operations that LLD part 4, 1.1 names; every other one answers `k01.unavailable.not_built` |
| `k01.internal.v1` | 0.2 | provided at the inner door: messages to people from K07, `exportRecords` for K17. A message for Teams or mail gets `k01.unavailable.not_built` |
| `k01.web.v1` | 0.15 | provided at the outer door. The application behind `openApplication`, `openConversation`, `openMessages`, `openHalts` and `getAsset` is in the image |
| `k02.identity.v1` | 0.28 | called: `pushAuthorization`, `token`, `endSession`, `listGroupMembers` for the role `incident-admins`, and `getAgent` for the agent of a halt; `authorize`, `callback` and `clientKeys` are passed on to K02 |
| `k02.events.v1` | 0.4 | followed: `mycelvion.k02.persons`, for who has left |
| `k02.id-token.v1` | 0.1 | what K02 says about somebody who has signed in |
| `k02.scim.v1` | 0.2 | passed on to K02's unit `k02-directory`, for the customer's IDM |
| `k04.registry.v1` | 0.11 | called: `listDirectory`, and `listEntries` for the tool of a halt |
| `k05.assistant.v1` | 0.8 | called: conversations, `ask` (always as a stream), `giveFeedback` |
| `k09.retrieval.v1` | 0.15 | called: `retrieve`, `getPassage` |
| `k11.action.v1` | 0.13 | called: approvals and executions |
| `k12.experience.v1` | 0.6 | called: the personal memory |
| `k14.halt.v1` | 0.8 | called: halts of people; followed through [go-trust](../../libs/go-trust/README.md) |
| `k16.budget.v1` | 0.3 | called: `listBudgets` |
| `k17.privacy.v1` | 0.12 | called: requests, exports, proofs; for the data that K01 itself has `confirm` and `checkLegalHolds`, through [go-privacy](../../libs/go-privacy/README.md) |
| `k17.events.v1` | 0.4 | followed: `mycelvion.k17.requests` |
| `k21.incidents.v1` | 0.6 | called: `reportBehaviour`, incidents, `listObligations` |
| `k21.report.v1` | 0.2 | followed: `mycelvion.k21.incidents`, for the consequence `notify` and the end of an incident |
| `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md); K01 writes the type `k01.session` |

## Image

The unit has its own `Dockerfile`, because the shared one of the Go services has only a program, and this image also has the web application. The `Dockerfile` builds the application with the build of `k01-web` and gives the program its digest. Its last step runs `/unit -check-application`, the check that the program also makes at its start: files that it refuses stop the build. `/packages` in the image names the packages of others that are in the script, for the bill of materials; nothing reads it when the unit runs. `tools/containers/build.sh` checks that the base images, Node.js and pnpm are the ones that all other units and checks have, and that nothing comes from another image.

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K13, K14, K18, the event transport, a PostgreSQL database of its own, and a certificate for the outside. K04, K05, K09, K11, K12, K16, K17 and K21 answer what people ask, and K02's unit `directory` what the IDM pushes; without them the unit runs, and those operations fail.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and the event transport in containers. The components it calls are the stand-ins of [go-trust](../../libs/go-trust/README.md), the browser is one of [go-service](../../libs/go-service/README.md).

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K01_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K01_ISSUER` | – | Address of the outer door for people and the customer's IDM, e.g. `https://mycelvion.example.org`. K02 has the same setting with the same value |
| `MYCELVION_K01_OUTSIDE_LISTEN` | `:8444` | Where the outer door is open |
| `MYCELVION_K01_OUTSIDE_CERTIFICATE_FILE` | – | Certificate for the outer door with the ones above it and its key, in PEM form |
| `MYCELVION_K01_K02_DIRECTORY_ADDRESS` | – | Address of K02's unit `directory` |
| `MYCELVION_K01_K04_ADDRESS` | – | Address of the registry |
| `MYCELVION_K01_K05_ADDRESS` | – | Address of the assistant |
| `MYCELVION_K01_K09_ADDRESS` | – | Address of the knowledge layer |
| `MYCELVION_K01_K11_ADDRESS` | – | Address of the action gateway |
| `MYCELVION_K01_K12_ADDRESS` | – | Address of the personal memory |
| `MYCELVION_K01_K16_ADDRESS` | – | Address of the budgets |
| `MYCELVION_K01_K17_ADDRESS` | – | Address of the component for data requests |
| `MYCELVION_K01_K21_ADDRESS` | – | Address of the component for reports and incidents |
| `MYCELVION_K01_CALLS_PER_MINUTE` | `600` | Calls that a person can make in a minute with one client, 1 to 100,000 |
| `MYCELVION_K01_QUESTIONS_PER_MINUTE` | `60` | Questions to the assistant among them, 1 to 10,000 |

K02's configuration names K01 in `clients` as `k01`, with the redirect address `<ISSUER>/signed-in`.

**Browsers do not accept the certificate that this version needs.** It has to be signed with ML-DSA. Until K01 can show another one, a TLS proxy of the operator stands in front of the outer door. Part 4 of the LLD, section "Deviations", says why, how, and until when. The proxy must leave the headers `Sec-Fetch-*` of the browser as they are, or nobody can sign in (`invalid.browser`). It must not collect the events of a stream, and must allow answers that take several minutes.

## Operations

An update replaces K13, K02 and K09 before K01, and K05 after it. Without `session_idle`, which K02 gives since `k02.identity.v1` 0.26, this version signs nobody in, and K01 has to know what K05 says about claims that are held back.

Health as in every unit. The notice `certificate for the outside` says from 14 days before its end that the certificate ends, or why a new file cannot be used; K01 then goes on with the one it has. Replacing the file is enough, K01 reads it every minute.

When the unit ends at its start with `the web application is damaged or belongs to another version`, somebody has changed the files in `/application` or mounted others there. Start it from the image as it was published. There is no setting for another application.

When nobody can sign in, the log lines of `signIn` and `signedIn` say why. `k02 refuses a request of s-k01: invalid_client` or `invalid_request` means that K02's configuration does not know K01 or has another redirect address, and `not allowed at all` that the versions of K01 and K02 do not fit together. The same line has K02's own code, and that of the component behind it when K02 is halted. `no Sec-Fetch-Site` for everybody means that the TLS proxy takes this header away; for one person it means that their browser is too old.

K01 needs K02 every two to three minutes for each session in use, or every tenth of the time that K02 lets a session rest if that is shorter. When K02 does not answer, the sessions stay, and the token that K01 has works until it runs out, for five minutes at most. After that requests fail with 503 until K02 is back. Every other failure of K02 lets the requests fail at once, and K01 asks again after ten seconds: `k02 does not say how long the session waits` means that K02 is older than K01.

When people get no answers, the log lines of `ask` say in `origin` which component has ended the question and why. `the stream is silent` means that K05 has let a question wait for more than three minutes, or has said nothing for 15 seconds.

The health report has two notices about sessions that have ended: `evidence of ended sessions` when K13 does not take the entries, and `ended sessions at k02` when K02 cannot be told. Both say since when something waits. Nothing has to be done by hand; it leaves in its order as soon as the other side answers.

The notice `data requests` says that requests of people about their own data cannot be carried out or confirmed, with the reason. Without an answer of K17 about legal holds K01 erases nothing. The notice `events` says that the event transport is not there; K01 works on, and hears of new requests later.

The notice `end of retention` says why messages are still there more than 30 days after their end: K17 does not say whether a legal hold keeps them, or the database does not remove them. Nobody finds them any more. K01 tries again every hour.

The notice `people to tell` says how many open incidents somebody does not know of who has to. Either nobody has the role `incident-admins` in the area of the incident, or the incident has no area. Give somebody the role, and look at the open incidents until then. The notice ends with the incident.

When a sender asks why people do not have a message, `getMessages` says for how many it is queued, delivered, undeliverable, expired or withdrawn. Queued means that they have not opened the application in the area of the message, or that its rate has not reached them yet.

Somebody who reports an error has a reference, which is the run. It is on the page they saw or in the header `Mycelvion-Run`, and it leads to the log lines and evidence entries of all components.

## Security notes

- What comes in at the outer door never reaches what is meant for components, and the other way round.
- Errors leave without their origin, the components they passed, and the reference to their evidence entry, also inside a stream. The log has all of it.
- Another component gets only what the contract of K01 names and has checked, and the token of the person for that component.
- An operation for people refuses strangers without an evidence entry, so that nobody outside can fill the evidence chain.
- K02 gets only its own cookie from the browser. The cookies of K01 never leave K01.
- The token of the customer's IDM goes to K02 and nowhere else. K01 cannot check it, and nothing of it is in the log.
- What K01 has to remember of a sign-in is in the database for ten minutes, sealed with a key of K18. The values that lead to it are there only as hashes.
- A sign-in is good once and only in the browser that has begun it. The code of K02 is bound to a key of this one sign-in.
- The database has the value of a session's cookie only as a hash, and the id_token behind it sealed. Nobody gets a cookie before the evidence chain has the begin of the session. Access tokens are only in memory.
- A request that changes something needs a proof that only the application can know (`Mycelvion-CSRF`), and the browser must not say that it comes from another site.
- What people are told is in the database sealed with a key of K18. Its sender learns for how many people a message is where, and never for whom.
- The words of a message go with the last of its people who is erased, in the same transaction.
- People find the messages of the area in which they work. Of their other areas they learn only how many wait there.
- K17 gets when, where, over which connection and until when somebody is signed in, and what they were told, but nothing that could open their session. It is the only one that gets it, and only for a request that it has sent itself.
- The addresses of people's devices are neither in the log nor in the telemetry.
- The program knows the digest of the web application, and does not start with another one. The files are read once, at the start.
- Every answer forbids other pages to show it, to read it, or to run scripts in it.
