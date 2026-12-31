# go-secrets

## Purpose

Gives a unit the credentials with which it signs in to systems outside of the installation ([ADR-0038](../../docs/decisions/ADR-0038.md), [K18 LLD part 3](../../docs/components/K18-keys-package-operations/lld-secrets.md), 3). Consumers: the Go units that hold credentials: the adapters of K10 and K11, the connectors of K09, `k01-front` and the voice adapters; first `k10-adapter`.

| Package | What it does |
|---|---|
| `secrets` | Reads a credential when a call needs it, keeps it in memory and gives it up in time |
| `secretstest` | Plays K18 for the tests of a component: stores, replaces and destroys credentials, tells changes over a real event transport, or gives no answer |

A unit connects once, when it starts:

```go
credentials, err := secrets.Connect(base, bus) // bus comes from events.Connect
...
value, err := credentials.Value(ctx, "secret/k10-adapter/main")
if err != nil {
	return err // a problem of the component: unavailable.credential or halted.keys
}
...
credentials.Refused("secret/k10-adapter/main") // the system outside did not take the value
```

| What happens | What the unit does |
|---|---|
| Many calls need the same credential | They ask K18 once. A call that ends does not wait for the answer |
| The time that K18 allows is over (`cache_max_s`, at most an hour) | The next call reads the value again |
| K18 tells a change | The value is given up at once, also one that is on its way at this moment |
| The system outside refuses the value | The next call reads it again, at most once per minute |
| K18 has no such credential, or it is destroyed | `unavailable.credential` |
| K18 does not answer | `halted.keys` as soon as the value in memory is over. K18 is asked again after two seconds |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.secrets.v1` | 0.3 | called: `readSecretValue` with the purpose `system.secret-read`, in the run of the call that needs the credential |
| `k18.events.v1` | 0.5 | watched: `k18.secret.changed` on `mycelvion.k18.secrets` |

A unit that connects has `k18.secrets.v1` under `calls` and the subject under `watches` in its `unit.json`. The error catalogue of its component needs `unavailable.credential`; without it the start ends.

## Run locally

Not a program.

## Test

Runs in CI: `tools/ci/check-go.sh libs/go-secrets`. The tests of the connection start NATS with Docker; those of the memory run in an artificial time.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_<KNN>_K18_SECRETS_ADDRESS` | – | Address of the unit `k18-secrets` |

## Operations

- A unit starts and is ready without K18. Only the calls that need a credential end with `halted.keys`.
- Without the event transport a unit learns of a new value when the old one is over or the system outside refuses it. The health report has the notice `events` then ([go-events](../go-events/README.md)).
- Every read is in the evidence chain, in the run of the call that needed the credential.

## Security notes

- A value is only in memory. It is not in the log, in an error or in an event.
- A value that was given up is never used again, even when K18 does not answer.
- A unit asks only for credentials of its own. K18 checks that by its certificate and answers everybody else as if the credential did not exist.
- What a value may look like depends on where it goes. A unit that puts one into a header, a command or a path has to check that it fits there.
