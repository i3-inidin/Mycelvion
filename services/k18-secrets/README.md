# k18-secrets

## Purpose

Keeps the credentials that components hold for systems outside the platform, such as the API key of a model provider or the password of a mail server ([ADR-0038](../../docs/decisions/ADR-0038.md)). Only the component that holds a credential gets its value. People store, replace and destroy values, and never see one again. Design: [HLD](../../docs/components/K18-keys-package-operations/hld.md), [LLD part 3](../../docs/components/K18-keys-package-operations/lld-secrets.md).

It is no part of the key service: that one starts before K13 and K02 and never sees a credential, and this unit has only sealed ones, for each of which it needs the key service.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k18.secrets.v1` | 0.5 | provided |
| `k18.events.v1` | 0.6 | published: `k18.secret.changed`, which tells the holder to read again |
| `k13.evidence.v1` | 0.6 | called: writes the entries `k18.secret` and finds them again |
| `k03.decision.v1` | 0.6 | called: `secret.manage` on `<owner>/<name>` for everything that people do |
| `k18.key-service.v1` | 0.6 | called: seals the values and the reasons people write, with `k18.secret` |
| `k02.identity.v1`, `k14.halt.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K02, K03, K13, K14, the key service of K18, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. The trust kernel are the stand-ins of [go-trust](../../libs/go-trust/README.md). The tests of `src/domain` need no containers.

## Configuration

The settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), with the prefix `MYCELVION_K18_`, and:

| Setting | Default | Meaning |
|---|---|---|
| `UPKEEP_INTERVAL` | `1m` | Time between two rounds of the upkeep: comparison with the evidence chain, end of overlaps, look for what expires. From `1s` to `1m` |
| `CACHE_TIME` | `1h` | How long a holder may keep a value in memory, from `0s` to `1h`. A shorter time makes the holders ask more often |

## Operations

- The unit is ready when it has compared its database with the evidence chain once. Until then everybody gets `k18.halted.provider`.
- The notice `upkeep of the secrets` in the health report says why the last round failed. Values that are readable stay readable, and nobody gets one whose overlap is over.
- The notice `credentials that expire` names the ones that end within 14 days or have ended. Get a new one from the system outside and store it; holders have it within seconds, and the one before stays readable for the overlap.
- The notice `events of the secrets` says since when events wait because the event transport does not take them. The change itself is in effect, and holders learn it at the latest after `CACHE_TIME`.
- **After a leak:** destroy the version here, and make the credential worthless at the system outside. Only that ends it for whoever has a copy, and a destroyed value is still in the older backups of the database, sealed.
- **After a restore of the database:** the first comparison destroys again what the evidence chain calls destroyed, over all of its epochs. If the chain has lost entries too, for example because both come from the same backup, nobody can repeat those: look in K01 at the versions that can be read as soon as the halt is released (during it the unit refuses that), and destroy again what has to be gone. Values that were stored after the copy are lost; store them again.
- **`k18.conflict.changed_meanwhile`** means that somebody else has changed the secret since the person looked at it. Nothing was stored. Look at the secret again. Without `based_on` in the request the last value wins.
- **After an error** a destruction may still take effect, as soon as the next comparison finds its entry. Read the versions before you repeat it, also after a loss in the evidence chain.
- Without the key service or the evidence chain nobody reads or changes a value (`k18.halted.keys`, `k18.halted.evidence`). The unit keeps a data key that it has opened for up to five minutes, so reading can go on for that long without the key service.
- Several instances can run. A change of a secret waits for those who are reading it, on all instances.

## Security notes

- A holder is known by its certificate alone. Another component gets the same answer whether a secret exists or not, and the evidence chain says who has asked for what.
- Every read is in the evidence chain before the value leaves the unit, and every change before it is stored.
- Only a person manages secrets, only K01 passes their request on, and K03 decides for every secret. A token that names an agent, or that belongs to a service account, is refused whatever K03 says. Changes need a sign-in of the last five minutes.
- No answer to a person, no line of the log, no entry and no event has a value.
- A value is sealed for its owner, its name and its version, a reason for its hash in the evidence chain. What somebody moves in the database cannot be opened there.
- No older value takes the place of a destroyed one.
- A value that somebody has also put into the name or the reason is refused before anything keeps either. No error and no line of the log repeats what was in a field.
- Who may manage no secrets gets the same refusal for a list whether there are any or not.
- Nothing happens during a halt: whoever holds a credential does not work then.
