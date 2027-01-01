# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow SemVer.

## [Unreleased]

### Added

- The unit as a hull: identity, contract, errors, halts and evidence; its operations are not built yet.
- The document that configures a guardian: its tool, senders, targets and routes, and the mail domains of the organisation.
- Reading of requests to a tool with a REST interface: only the routes of the document, one spelling for every value, unknown headers and members blocked, and the request to the tool made of what was read.
- Checks of action token and receipt: signatures of K19 and K11, time, tool, action, target, area and step, and the hashes of parameters and contents.
- The order of all checks: halts first and last, one use right before the tool, and an entry in the evidence chain for everything that is stopped.
- The listener for the requests to the tool, connected with K13, K14, K18 and K19. Every request ends where the first missing part would come.
- The memory of used tokens in a database of its own: a token reaches the tool at most once, also with several instances and after a restart.
- Detectors of its own for account numbers, recipients, amounts of money and personal data in the content of a request.
- What the detectors search in a request, as its action type describes it. A request that names files is blocked, because nobody can look into them yet.
- Prohibitions in Rego can be read and asked, with another evaluator than that of K11. A rule that fails or takes too long has no answer, which is not the same as silence.
- What an agent wanted and did not get counts in `refusals`, with tool and type of the action (`k15.telemetry.v1`).
- The prohibitions in force come from K11 when the unit starts and every minute after that. One that speaks blocks a request; without current ones, or when one has no answer, the request is halted.
- Rule documents of K11 are taken over only as a whole: every hash and both signatures of every document have to fit, and a prohibition of the product has to be among them.
- The connection to the tool: TLS 1.3 to a server with a certificate from the configured trust anchor, one request on each connection, and never a second attempt.
- Limits for recipients: at most two requests of one agent to the same external domain and to the same internal address in 24 hours, or what the document says (`k20.configuration.v1` 0.3). They are counted with the mark on the token in one statement, for all instances together, and the database shows no recipient. Without the key with which earlier requests were counted the unit halts.
- Halts, the end of the action token and the remaining time are checked once more directly before a request goes to the tool.
- Requests that pass every check reach the tool.
- The event `k20.blocked` (`k20.events.v1` 0.5). It says whether anything was sent to the tool with the token, so that K11 can believe a block. Events wait in the database while the event transport is away.

- A sender can ask with `GET /` which requests the unit takes (`k20.routes.v1` 0.1, `k20.stop.v1` 0.2). The answer does not name the address of the tool, and a halt stops it.

- A request is blocked if a parameter names another place than the target (`place` of a route, `k20.configuration.v1` 0.5, `k20.routes.v1` 0.2), or if a mail does not say that it leaves from the target. A route for an action type with such a parameter has to say whether it names the target (`place`) or something inside it (`place_inside`, only where `k11.action-types.v1` 0.7 allows it); otherwise the unit does not start.

- The description of the unit says at which port it waits for the senders and where its configuration names them (`k18.unit.v1` 0.14).

### Changed

- A request that is blocked because of its body, its route or a header names its action token and uses it up, like every other block. K11 learns that nothing was sent.
- A request whose body does not arrive as a whole ends with `k20.unavailable.incomplete` (`k20.errors.v1` 0.2) and is no longer a block: its action token stays as it is, and it does not count as a refusal.
- During a halt a request that cannot be read does not use up its action token either.
- A value in a path has no semicolon, question mark or number sign, because some servers cut off what follows them. A target whose resource cannot be in a path ends the start.
- A document with two routes for the same action type and target ends the start (`k20.configuration.v1` 0.4), because a sender would have to guess.
- A block uses up its action token. A later request with the same token is blocked as well.

### Fixed

- After an emergency rotation of the key of K19 or K11, the guardian blocked requests by the new key and used up their tokens, for up to a minute. Now it reads the keys again first, and halts when K18 does not answer.
- A sender learns what became of a request also when the time of its call ends. The guardian and its sender stopped at the same moment before, and the sender saw only silence. The work now ends a tenth of its time earlier, and 200 ms at most: before the request was sent, with `k20.unavailable.deadline` and nothing is sent any more; after that, with `k20.unavailable.no_answer` as before.
- Reading the body and the checks end with the time of the sender. They went on before, each up to its own limit, for a request that could not be sent any more.
