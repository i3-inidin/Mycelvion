# k11-adapter-rest

## Purpose

Carries decided actions to tools with a REST interface and holds their credentials. Design: [HLD](../../docs/components/K11-action-gateway/hld.md), [LLD](../../docs/components/K11-action-gateway/lld.md) 4.1.

The gateway `k11-action` has decided everything before and has used up the action token. This unit turns the action into one request of the tool, sends it once through the guardian of the tool, and says what is known about the outcome. It keeps nothing, repeats nothing and has no routes of its own: it asks the guardian which requests it takes.

| Case | State |
|---|---|
| A tool behind a guardian | Built |
| A tool without a guardian, or one that checks the token itself | `k11.unavailable.not_built` |
| Contents beside the parameters, e.g. attachments | `k11.unavailable.not_built` |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k11.tool.v1` | 0.3 | provided, for `k11` only |
| `k20.routes.v1`, `k20.stop.v1` | 0.2 | read: what the guardian of a tool answers |
| `k18.secrets.v1`, `k18.events.v1` | – | called and watched through [go-secrets](../../libs/go-secrets/README.md): the credentials of the tools |
| `k02.identity.v1`, `k13.evidence.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K13, K14, K18 and the guardian of each tool.

## Test

`go test ./...` in this directory, in CI and without containers. The tests play the guardian, also one that breaks off, hesitates, or answers in a way that its contract does not allow. No real tool is ever called.

## Configuration

Only the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the event transport ([go-events](../../libs/go-events/README.md)) and of the credentials ([go-secrets](../../libs/go-secrets/README.md)), with the prefix `MYCELVION_K11_`. Where a tool is comes with each action.

## Operations

- **A tool needs three things:** its guardian with the routes, its entry in the configuration of the gateway, and its credential in K18 under `secret/k11-adapter-rest/<tool>`. The credential is the whole value of the header, e.g. with the word `Bearer` in front.
- `k11.unavailable.not_built` for a tool that is built means that the gateway and the guardian know different things, e.g. another version or another name of a header. The log of this unit says which.
- `k11.invalid.parameters` names the parameter that no request to this tool can hold, never its value.
- An outcome that nobody knows has a warning in the log, with the reason. The gateway keeps the execution as `unresolved`. In the measurement `calls.duration` such a request has the code `k11.internal.bad_response`; one that was never sent has `k11.unavailable.target`.
- `k11.unavailable.deadline` means that less than two seconds were left, so the action was not sent.
- A halt of the tool, of the action type or of the action token stops a check and an action (`k11.halted.halt`). A halt names the tool by its ID, without the version.
- **A new credential** goes into K18. The unit uses it as soon as K18 has said so, at the latest after an hour.

## Security notes

- The unit connects only to guardians, with the certificates of the installation. It has no way out of the installation and no database.
- Credentials are only in memory and go only into the header that the guardian names.
- Action token and receipt go to the guardian and nowhere else.
- What a tool answers stays unread, except for its status.
- No log line has the address of a request or anything of an answer, because both can hold content.
