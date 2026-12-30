# k02-identity

## Purpose

Knows who somebody is and issues the access tokens of the platform. The customer's IDM is the only source: K02 has no accounts of its own. Design: [HLD](../../docs/components/K02-identity/hld.md), [LLD](../../docs/components/K02-identity/lld.md).

Built so far:

- the directory: the people of the IDM under pseudonyms, their groups and areas, and the list of what was cut off;
- the tokens of components: on their own account, and for the person whose request they work on.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k02.identity.v1` | 0.15 | provided: `token` (client credentials, token exchange), `jwks`, `listRevocations`, `getFacts` for people and components; every other operation answers `k02.unavailable.not_built` |
| `k02.access-token.v1` | 0.3 | every token it issues |
| `k02.events.v1` | 0.2 | published |
| `k02.configuration.v1` | 0.2 | read at the start |
| `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

The unit is certified as `k02`, the name every caller checks. A component therefore needs one address, `K02_ADDRESS`, for everything it asks K02, `getFacts` included.

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K13, K18, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL and NATS in containers. K13 and K18 are the stand-ins of [go-trust](../../libs/go-trust/README.md).

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K02_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K02_CONFIGURATION_FILE` | – | File with the configuration of the installation |
| `MYCELVION_K02_ISSUER` | – | Public address of K02; it is the issuer in every access token |

The configuration is a JSON document of the contract [`k02.configuration.v1`](../../contracts/k02-configuration.schema.yaml). It holds no secret:

```json
{
  "areas": ["default"],
  "connections": [{ "id": "staff", "issuer": "https://idm.example.org/realms/staff" }],
  "services": [{ "name": "k09-sharepoint", "scopes": ["read:knowledge", "write:knowledge"] }]
}
```

`services` lists the components that may act without a person, by the name in their certificate. A component that is not listed gets no token of its own.

With several areas, each connection also says which groups lead to which area: `"areas": [{ "group": "<identifier at the IDM>", "area": "works" }]`.

## Operations

Health as in every unit. Two notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `evidence of changes` | K13 does not take the entries about people. Their changes are effective already; nobody else hears of them until K13 takes the entries |
| `events of changes` | The event transport does not take events. Verifiers still learn within ten seconds from the list what was cut off |

Both say since when they wait and why. Nothing has to be repeated by hand.

A component that gets no token learns only an error of OAuth. The reason is in the log line of the request, e.g. `no token: not_listed`, and in the evidence entry `k02.token.exchange`; [LLD 5.4](../../docs/components/K02-identity/lld.md) explains each reason.

## Security notes

- Names and e-mail addresses are in the database only in sealed form, under a data key per person that K18 wraps. Logs, events and evidence have pseudonyms only.
- A person is known by issuer and immutable subject. The same e-mail address with another subject is another person.
- A sign-in never brings back somebody whom SCIM, the reconciler or an administrator has suspended or removed.
- A change that takes the platform away from somebody cuts off all their tokens in the same transaction.
- The key of the tokens never leaves K18. A token is signed, then recorded in K13, and only then given out.
- A component can only exchange a token that was made out to it, and the new one is never worth more.
