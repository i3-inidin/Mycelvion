# k20-guardian

## Purpose

A guardian: the last barrier before one tool. It checks every request on its own once more and can only block. Design: [HLD](../../docs/components/K20-guardians/hld.md), [LLD](../../docs/components/K20-guardians/lld.md). Its certificate carries the name `k20`, or `k20-<name>` where an installation has several guardians.

The unit has two listeners: one for its contract, and one for the requests to the tool. `src/api/proxy.rs` takes the latter from the senders that the document names; `proxy/senders.rs` tells them which requests the unit takes. `src/domain` reads them, rebuilds them, and checks them against halts, action token and receipt; `guard.rs` has the order of all checks, `detect` finds in the content what the prohibitions ask about, and `rulebook` checks the rule documents of K11 and asks the prohibitions in them, which `src/adapters/rulebook.rs` keeps up to date. `limits` says for whom a request counts, `src/adapters/recipients.rs` hides them, and `src/adapters/memory.rs` counts them in the statement that uses up the token. Only then `src/adapters/tool.rs` sends the request to the tool. When a request is blocked, `src/adapters/blocks.rs` uses up its token and tells the other components. The operations of the contract are not built yet, and neither are the probes and the translators for Graph, SMTP and Envoy.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k20.guardian.v1` | 0.5 | provided |
| `k20.errors.v1` | 0.2 | the errors of the unit |
| `k20.events.v1` | 0.6 | published: `k20.blocked`; `k20.probe.failed` is not built yet |
| `k20.configuration.v1` | 0.5 | the document of the operator |
| `k11.action-types.v1` | 0.7 | the parameters of the action types of the product; compiled in |
| `k11.receipt.v1` | 0.3 | checked on every request |
| `k11.parameter-corpus.v1` | 0.1 | tests: the same hashes as in K11 |
| `k11.detector-corpus.v1` | 0.2 | tests: the detectors find what those of K11 find |
| `k11.rule-corpus.v1` | 0.1 | tests: a rule means what it means in K11 |
| `k11.rulebook.v1` | 0.3 | tests: the functions that a rule can call |
| `k11.action.v1` | 0.13 | asked for the rule documents in force, every minute |
| `k19.action-token-claims.v1` | 0.4 | checked on every request |
| `k19.action-token.v1` | 0.4 | asked for the state of every token |
| `k20.stop.v1` | 0.2 | what a sender gets in place of the answer of the tool |
| `k20.routes.v1` | 0.2 | what a sender gets when it asks which requests the unit takes |
| `k13.evidence.v1`, `k14.halt.v1`, `k18.key-service.v1` | – | called through [rust-trust](../../libs/rust-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation; it needs K22, K11, K13, K14, K18, K19, the event transport and a PostgreSQL database of its own. `tools/containers/build.sh services/k20-guardian` builds the image.

## Test

`cargo test` in this directory. `tests/contract` runs the unit against stand-ins of the trust kernel, K11, K19 and the tool and sends it signed requests; `tests/integration` checks the memory of used tokens and limits, the key that hides recipients, and what becomes of events about blocks. Both start PostgreSQL with Docker, and `tests/contract` also the event transport.

## Configuration

The settings of every unit ([rust-service](../../libs/rust-service/README.md)), of the trust kernel ([rust-trust](../../libs/rust-trust/README.md): `K13_ADDRESS`, `K14_ADDRESS`, `K18_ADDRESS`), of the database ([rust-store](../../libs/rust-store/README.md): `DATABASE_…`) and of the event transport ([rust-events](../../libs/rust-events/README.md): `EVENTS_ADDRESS`, `EVENTS_SERVER`), with the prefix `MYCELVION_K20_`, and:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K20_CONFIGURATION_FILE` | – | File with the document `k20.configuration.v1`: tool, mail domains of the organisation, senders, targets, routes and limits ([LLD](../../docs/components/K20-guardians/lld.md) 5.1). [An example](tests/configuration.json) is that of the test installation |
| `MYCELVION_K20_K11_ADDRESS` | – | Where K11 is |
| `MYCELVION_K20_K19_ADDRESS` | – | Where K19 is |
| `MYCELVION_K20_TOOL_LISTEN` | `:8444` | Where the unit takes the requests to the tool. The way for the senders is opened at the port in `unit.json`, so another port needs another rule in the network |

The unit reads the document once, when it starts. A document that does not match its contract, that contradicts itself, or whose trust anchor cannot be read, ends the start.

## Operations

**An installation can have only one guardian for now**, and so only one tool behind it: all guardians would share a name and the subject of their events, and one could report for another that nothing was sent ([LLD](../../docs/components/K20-guardians/lld.md) 5.1, L20-10). K11 does not start with a second one in its configuration. Several instances of the one guardian are no problem.

Health as in every unit; without a current halt state, prohibitions that count, or its database the unit is not ready. One log line for each request, without content; requests to the tool have the operation `forward` there and in the measurements, and questions about the routes `routes`. `refusals` counts what an agent wanted and did not get, by agent, tool, type of the action and code, when the signature of the action token is valid. The header `Mycelvion-Guardian` of an answer says whether the tool has given it.

The adapter of K11 has no routes of its own. It asks for those of the document with `GET /` at the address for the requests to the tool, without an action token, and only the senders of the document get an answer (`k20.routes.v1`). A wrong route in the document is therefore used by the adapter as well and shows nowhere as a block: **check each route against the documentation of the tool before you approve the document.** Two resources that differ only in upper and lower case are two targets here, although a tool may take them for one.

Some action types have a parameter that names a place at the tool, e.g. `location` of `file.write` and `system` of `ticket.create`. A route for them says what that place is, or the unit does not start: `"place": "location"` when it has to be the target, `"place_inside": "location"` when it is something inside the target, which only `file.write` can have. **With `place_inside` nobody compares the parameter**, so an agent that may write to the target reaches every place in it. The unit logs these parameters at every start, and `GET /` shows them to senders; there is no notice in the health report, because it would never go away. With `place` the adapter of K11 compares too, before the action token is used, as soon as K11 carries out actions. Nobody asks for `place` in a route for an action type from a package: look whether it has such a parameter before you approve the document.

The unit reads the rule documents of K11 when it starts and every minute after that, and uses the last ones for five minutes at the most. `prohibitions` is a notice when they are not renewed, and when a rule cannot be read; every request that such a rule is about ends with `k20.halted.rules`. The log names the prohibitions in force whenever they have changed, and for each rule without an answer the rule, the line and the reason.

The database holds the IDs of tokens that have reached the tool or were blocked until an hour after their end, and what counts for the limits for a week, the longest time that the document can name; while they are not forgotten, `used tokens` is a notice. All instances of a guardian share it. It must not lose what it has confirmed, so `synchronous_commit` stays on and a standby is synchronous. It needs no backup: after a loss the unit starts with an empty one. **Give the unit a new database only when all its instances are stopped**, and never one from a backup: an instance that still uses the old one would let a token through that another instance lets through as well, and an event would say that nothing was sent although the other one has sent it. In the first half minute of a new database every request ends with `k20.halted.memory`, because nobody can say whether its token was used before.

A request that reaches somebody by address needs the key in the table `index_key`, which only K18 can open (purpose `k20.data`). The unit makes it with the first such request, opens it again every minute, and uses the open one for five minutes at the most. `recipients` is a notice when that has failed the last time; without the key these requests end with `k20.halted.keys`, and the others go on. They also end like this when the row of `index_key` was replaced or deleted while there are rows in `sends`, because the limits would begin at zero otherwise; `limits` is a notice then. If the key does not come back, give the unit a new database, and the limits begin at zero; or wait for a week, until no earlier request counts any more. When the unit starts, it logs the action types from packages, which have no limits for recipients.

Every block is an event for K11 and K21. The unit works without the event transport: the events wait in the table `outbox`, and `events` is a notice with the reason. `blocks` is a notice when the database has not taken events; they wait in the memory of the instance and are lost when it ends. It also says how many events were lost since the instance started, and why the last one: too many waited, or the database or the contract refuses it. For each of them the log has the line `an event about a block is lost` with the ID of the token and the entry of the evidence chain, with which the execution can be cleared up in K11. A block holds in all these cases, but K11 does not learn that nothing was sent, and takes the end of the execution for unknown until the event comes.

`mycelvion.k20.tls.classical_handshakes` counts the connections to the tool that are not post-quantum throughout, by their part: `certificate`, or `key-exchange` where the document allows it. Both are registered exceptions ([LLD](../../docs/components/K20-guardians/lld.md) 9).

## Security notes

- The unit holds no credential of the tool: K11 sends it with each request (ADR-0033). The document that configures it never contains one.
- The tool is known by its certificate, which has to come from the trust anchor of the document. The authorities of the operating system count for nothing.
- The database shows neither agents nor recipients: the tables have indexes made with a key that only K18 can open. How often the same index comes can still be seen.
- What a guardian detects can be read without a certificate, so that nobody expects more of it than it does.
