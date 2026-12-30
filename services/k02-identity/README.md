# k02-identity

## Purpose

Knows who somebody is and issues the access tokens of the platform. The customer's IDM is the only source: K02 has no accounts of its own. Design: [HLD](../../docs/components/K02-identity/hld.md), [LLD](../../docs/components/K02-identity/lld.md), sign-in of people in its [part 4](../../docs/components/K02-identity/lld-sign-in.md).

Built so far:

- the directory: the people of the IDM under pseudonyms, their groups and areas, and the list of what was cut off;
- the tokens of components: on their own account, and for the person whose request they work on;
- the connection to the IDM over OpenID Connect, with everything K02 checks there. People cannot sign in to the platform yet: the way from K01 through K02 follows.

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k02.identity.v1` | 0.16 | provided: `token` (client credentials, token exchange), `jwks`, `clientKeys`, `listRevocations`, `getFacts` for people and components; every other operation answers `k02.unavailable.not_built` |
| `k02.access-token.v1` | 0.3 | every token it issues |
| `k02.events.v1` | 0.2 | published |
| `k02.configuration.v1` | 0.3 | read at the start |
| `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |

The unit is certified as `k02`, the name every caller checks. A component therefore needs one address, `K02_ADDRESS`, for everything it asks K02, `getFacts` included.

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K13, K18, a PostgreSQL database of its own and the event transport.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, NATS and Keycloak in containers. K13 and K18 are the stand-ins of [go-trust](../../libs/go-trust/README.md). Two IDMs play the customer's: a small one in the test process that can say anything, and a real Keycloak with the realm `src/adapters/idm/idmtest/realm.json`, which is set up in the way K02 asks of every IDM.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K02_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K02_CONFIGURATION_FILE` | – | File with the configuration of the installation |
| `MYCELVION_K02_ISSUER` | – | Public address of K02, which browsers and the IDM reach as well; it is the issuer in every access token |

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

### Connecting an IDM

A connection over which people sign in also has `sign_in`:

```json
{
  "id": "staff",
  "issuer": "https://idm.example.org/realms/staff",
  "sign_in": {
    "client_id": "mycelvion",
    "trust_anchor": "-----BEGIN CERTIFICATE-----\n…\n-----END CERTIFICATE-----\n"
  }
}
```

1. The IDM's administrator registers K02 with the redirect address `<ISSUER>/v1/callback/staff` and the keys from `<ISSUER>/v1/client-keys`, and lets the id_token carry the claims that [LLD part 4, 2](../../docs/components/K02-identity/lld-sign-in.md) lists. There is no password to exchange.
2. `trust_anchor` has the certificates of the authority behind the IDM's TLS certificate. K02 trusts no other authority for this IDM. When the IDM moves to another one, nobody signs in until somebody has checked it and changed this text.
3. **The IDM needs a certificate that is signed with ML-DSA, and TLS 1.3 with X25519MLKEM768.** An IDM that has neither gets a TLS proxy of the operator in front of the addresses K02 calls. Part 4, 3 of the LLD says why, how, and until when.
4. `subject_claim`, `groups_claim`, `scopes` and `discovery` are for IDMs that differ from the usual, e.g. `"subject_claim": "oid"`.

## Operations

Health as in every unit. These notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `evidence of changes` | K13 does not take the entries about people. Their changes are effective already; nobody else hears of them until K13 takes the entries |
| `events of changes` | The event transport does not take events. Verifiers still learn within ten seconds from the list what was cut off |
| `sign-in over <connection>` | K02 cannot read the metadata or the keys of this IDM, or does not accept them. Nobody signs in over it; everything else works |

Each says since when and why. Nothing has to be repeated by hand: K02 tries again by itself.

A component that gets no token learns only an error of OAuth. The reason is in the log line of the request, e.g. `no token: not_listed`, and in the evidence entry `k02.token.exchange`; [LLD 5.4](../../docs/components/K02-identity/lld.md) explains each reason.

## Security notes

- Names and e-mail addresses are in the database only in sealed form, under a data key per person that K18 wraps. Logs, events and evidence have pseudonyms only.
- A person is known by issuer and immutable subject. The same e-mail address with another subject is another person.
- A sign-in never brings back somebody whom SCIM, the reconciler or an administrator has suspended or removed.
- A change that takes the platform away from somebody cuts off all their tokens in the same transaction.
- The key of the tokens never leaves K18. A token is signed, then recorded in K13, and only then given out.
- A component can only exchange a token that was made out to it, and the new one is never worth more.
- K02 takes from an IDM only what the pinned channel brings and what holds against the checks of LLD part 4, 1. It keeps none of the IDM's tokens.
- RS256 is accepted in id_tokens of the IDM and nowhere else; it is a registered exception (LLD part 4, 3).
