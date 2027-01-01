# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit with its two doors: one for components of the platform, one for people and their programs.
- The way of browsers and of the customer's IDM through the outer door to K02.
- Answers for callers from outside that name neither a reason nor another component.
- The begin of a sign-in over K02, and pages for people when it cannot begin.
- A link of somebody else, on a page, in a mail or in a document, begins no sign-in; it leads to the application, with the connection to the IDM that the link names.
- A browser that does not say where its request comes from cannot sign in, and the person learns that it is not supported (`invalid.browser`).
- A sign-in over a connection that does not exist says so, instead of asking people to try again (`invalid.connection`).
- The session keeps the connection that its sign-in named, `getSession` says it, and K17 gets it with `exportRecords`. The link on the page of an error leads back over the same connection.
- The end of a sign-in: a session with an entry in the evidence chain, and its cookie in the browser.
- Requests over a session: who somebody is, in which area they work, for what purpose, and whether the request comes from the web application itself.
- What the application may know about its session (`getSession`), and going on in another area (`chooseArea`), also from one that is halted.
- Every request of the application says for which area it is meant (`Mycelvion-Area`). If the session is in another one, nothing happens (`k01.conflict.area`). Only halts do not look at it. A tab that is open during the update does not name the area yet and gets 400 for everything until somebody loads it again.
- A look at the session in between that does not count as a use (`glanceAtSession`), and going on with it because the person wants to (`continueSession`). How long a session waits comes from K02 (`session_idle`).
- Pages of other hosts cannot use a session, not even for reading, and signing out also ends a session whose time is over.
- While K02 or K18 does not answer, the token that K01 has works until it runs out. Nobody whose token works for another minute waits longer than a second for a new one.
- A page can end a session only if its time is over (`signOut` with `only_if_over`), so that it does not end one with which the person has just gone on in another tab.
- K02 hears of every end of a session, also of one by time.
- Limits for the calls and questions of a person in a minute.
- Conversations with the assistant, questions with their answers in one piece or as a stream, feedback on answers, search and passages.
- The contracts name for every operation the errors that can come before its handler.
- The way of the customer's IDM to K02: what it pushes over SCIM 2.0 goes through the outer door.
- What belongs to a person: their memory (K12), their budgets (K16), and requests about their own data with what each component has and with the proof (K17).
- What a person answers for: referrals and unresolved actions (K11), incidents and obligations (K21). Everybody can report what an agent or a tool has done, and look for agents that take requests (K04).
- People see, order, confirm and release halts (K14), during every halt. Who confirms or releases one does so for the halt as the page showed it (`revision`); if it has come back or somebody has agreed to its release since, nothing happens (`k01.conflict.halt_changed`). The session says to everybody what stands still for them, and people can go on with it, choose an area and sign in meanwhile.
- What K01 has about a person when K17 asks: their sessions, which go to K17 with `exportRecords` for a request for access and end with a request for erasure.
- Messages to people in the web application: one queue for all components, with the text in the language of the reader, at the rate that the sender names, until the message ends or is taken back. K17 gets the messages of a person too, and an erasure leaves only numbers of them.
- Notices from events: people learn of incidents about something for which they answer or, with the role `incident-admins`, of those of their area (K21), and how their requests about their own data have ended (K17).
- Nothing waits any more for people who have left the organisation (K02).
- After an erasure the words of a message go as soon as nobody is left for whom they are.
- The web application: it is in the image, the program checks it at the start and gives it out. Somebody who opens an address where nothing is gets a page with the way back.
- When K02 does not take the requests of K01, or cannot use the answer of the IDM, people learn that administrators have to look at it, and those get an alert when it happens repeatedly (`unavailable.configuration`).
- The errors of K01 keep the reason of K02 and its origin, and a halt behind K02 says that the platform is paused, also when it stops K02 while the person is at the IDM. Only a connection that K02 does not have counts as a wrong link.
- The end of a session: signing out (`signOut`), a new sign-in in the same browser, 30 minutes without a request, 8 hours, or no more tokens from K02. The evidence chain and K02 hear about it as soon as they answer.

### Fixed

- A halt of the key `k01.data` itself ends the sessions that it has sealed. Before, people looked signed in, and every operation failed with `k01.halted.keys`.
- After an emergency rotation of the key of K02, K01 read an id_token by the new key as a wrong answer of K02, for up to a minute. Now it reads the keys again first, and says that the platform is halted when nobody can tell which keys count.
