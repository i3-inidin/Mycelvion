# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- Directory of people: pseudonyms, groups, areas, sealed names, and what follows from what the IDM says.
- Evidence and events of every change through the outbox, in this order.
- Facts about people for decisions, and the list of what was cut off.
- Configuration of the installation as one checked document.
- Tokens: client credentials for listed components, token exchange for the next component, verification keys.
- Facts about the components that act on their own account.
- Connection to the customer's IDM over OpenID Connect: pinned channel, metadata and keys, checks of the id_token, keys with which the IDM recognises K02.
- Description of the unit for whoever runs it.
- Way of a person from K01 to the IDM and back with a code: pushed requests, registered addresses and scopes, values that are good once, the same browser, and who may come in with a sign-in.
- Sessions: a code gives K01 an access token and an id_token, and the id_token every further token until the person signs out, is idle for too long, or loses their access. Metadata for clients.
- Unit `directory`: the customer's IDM pushes its people over SCIM 2.0, with a bearer token of which K02 has only the hash. `MYCELVION_K02_UNIT` says which unit an instance is.
- The manager of a person in the facts for decisions.
- Measurements and steps for K15, which say nothing about people.
- `resolvePeople`: K09 finds the pseudonyms of the people whom a source names by their identifiers at the IDM.
- Unit `reconciler`: it reads the directory of the IDM over SCIM 2.0 at regular intervals and takes the platform from whoever is not there any more, although nobody has pushed it. Configuration `listing` of a connection.
- Roles: the configuration gives the members of a group at the IDM a role of the platform, per area, and the facts for decisions name it. Configuration `roles` of a connection.
- Event `k02.finding` for K21, once for every group of the configuration that the IDM does not have.
- Agents: people create them, answer for them, review them and switch them on and off; K04 has to admit an agent before it works. Facts about agents for the decisions of K03. Configuration `agent_rules`; settings `K03_ADDRESS` and `K04_ADDRESS` of the unit `token`, which needs at least eight connections to its database.
- The answer with a token of a session says in `session_idle` how long the session goes on without another one, so that K01 can warn the person in time.
- `listGroupMembers`: K07 and K01 learn who belongs to a group or has a role in an area, so that a message can go to everybody.
- Requests of people over K17: `exportPerson` hands over what K02 has about somebody, and an erasure leaves only the pseudonym. Setting `K17_ADDRESS` of the unit `token`.
- Errors in the form of OAuth have the problem as a further field, so that components see where a halt began.
- A sign-in over a connection that does not exist has a code of its own, `k02.invalid.connection`, so that K01 tells a wrong link from a fault of the installation.
- When a halt stops a sign-in, the browser comes back to K01 with `error_class=halted`, so that the person reads that the platform is paused. `k02.identity.v1` 0.28.0. The page of K02 itself says it too.
- The health report says for an hour when somebody could not sign in because of the connection to their IDM. Before, nobody was told as long as there were only a few. An IDM that does not say when a person signed in (claim `auth_time`), or names a time to come, is such a case with the reason `auth_time`; before, K01 asked the person to sign in again, which did not help. When the IDM does not accept K02 as its client, K01 gets `server_error` and no longer sends people away to try again later.
- Delegations: a person who has just signed in lets an agent act for them, within what the agent and its area allow, and ends it again; so do those who answer for the agent, administrators, and K02 itself when the person leaves or the agent is retired. K03 learns of a delegation with the facts about the person. While the key `k02.data` is halted, people still find and end what they have delegated, without their own words (`words_withheld`, `k02.identity.v1` 0.30.0). `delegation_days` and `confirmation_days` of `agent_rules` have an effect now.

### Changed

- **A component gets tokens only for the components that it calls.** The configuration lists them (`audiences`, `k02.configuration.v1` 0.10.0), and K02 refuses every other exchange with `invalid_target`. Before, every component with a token of a person got further ones for any component. **Add the list before the update:** without it the new version does not start, and its log names `audiences`. The README says how to get the list from the descriptions of the units.
- K02 does not start when `audiences` has no entry of `k02` for `k03` (`k02.configuration.v1` 0.11.0), and its log names it. Before, it refused every question about the rights of a person as if the person had none.
- When `scim` is taken out of the configuration, the sign-ins keep those people current whom SCIM has brought.
- From the outbox K02 proves only what it has done by itself: changes of people, comparisons, and the ends of delegations that follow from something else. Any other entry there stops it, so nobody who can write into the database gets an erasure or a decision proven.

### Fixed

- When the token endpoint can remember no further proof of possession, it answers `temporarily_unavailable`, and no longer `invalid_dpop_proof` with an entry that the proof was wrong.
- While the key `k02.data` is halted, people whom K02 knows can sign in with the names it has. Before, nobody could whom only their sign-ins keep current, not even those who can end the halt. The entry of the sign-in says so. **K13 is updated before K02:** an older K13 refuses this entry, and then the sign-in fails as long as the halt lasts.
- While the key `k02.data` is halted, a suspension that an IDM pushes counts at once, and a comparison with a listing goes on without the names. Before, whoever was suspended at the IDM or lost their groups there kept the platform until the halt ended.
- A push without `active`, for example with a new name, leaves the suspension of a listing to the listing. Before, somebody who came back into an allowed group stayed suspended until the IDM pushed `active=true`.
- K02 gives out the keys for tokens as K18 publishes them now. Before, they could be a minute old, and after an emergency rotation the other components refused good tokens with them.
- After an emergency rotation of the key for tokens, an instance of K02 refused what another one had just signed with the new key, and K01 ended the session. It asks K18 again now before it refuses anybody.
- K02 asks K18 for the key by which IDMs recognise it, because K18 makes this key only on request. Until it is there, the health report says so.
- An entry that waits for K13 during an update of K02 is sent with the version of its type with which it was made. Before, it got the number of the new version, whose fields it does not have.
