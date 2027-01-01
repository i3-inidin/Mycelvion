# k02-identity

## Purpose

Knows who somebody is and issues the access tokens of the platform. The customer's IDM is the only source: K02 has no accounts of its own. Design: [HLD](../../docs/components/K02-identity/hld.md), [LLD](../../docs/components/K02-identity/lld.md), sign-in of people in its [part 4](../../docs/components/K02-identity/lld-sign-in.md), how the IDM's people come in and lose the platform in its [part 6](../../docs/components/K02-identity/lld-provisioning.md).

Built so far:

- the directory: the people of the IDM under pseudonyms, their groups and areas, who belongs to a group, whom a source of knowledge names, and the list of what was cut off;
- the tokens of components: on their own account, and for the person whose request they work on;
- the connection to the IDM over OpenID Connect, with everything K02 checks there;
- the way of a person from K01 to the IDM and back to K01 with a code;
- the session of a person at K01, from the code to the sign-out;
- the agents: who answers for each, how far it may go at most, when it works, and who has reviewed it;
- the service at which the IDM pushes its people (SCIM 2.0);
- the comparison with the directory of the IDM at regular intervals, which notices who has left;
- the requests of people: what K02 has about them goes to K17, and an erasure leaves only the pseudonym.

The program runs as one of several units, which share a database. Each has a description of its own (`unit.json`, `unit.directory.json`, `unit.reconciler.json`), and `MYCELVION_K02_UNIT` says which one an instance is:

| Unit | Certified as | Answers |
|---|---|---|
| `token` (without the setting) | `k02` | `k02.identity.v1`: everything that other components ask K02 |
| `directory` | `k02-directory` | `k02.scim.v1`: what the customer's IDM pushes |
| `reconciler` | `k02-reconciler` | Nothing; it compares the directory with what the customer's IDMs list |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k02.identity.v1` | 0.30 | provided: `discovery`, `pushAuthorization`, `authorize`, `callback`, `token` (code of a sign-in, token exchange, client credentials), `endSession`, `jwks`, `clientKeys`, `listRevocations`, `getFacts` for people, components, agents and delegations, `resolvePeople`, `listAgents`, `createAgent`, `getAgent`, `changeAgent`, `recordReview`, `listDelegations`, `createDelegation`, `getDelegation`, `revokeDelegation`, `listGroupMembers`, `exportPerson`; every other operation answers `k02.unavailable.not_built` |
| `k02.access-token.v1` | 0.3 | every access token it issues |
| `k02.id-token.v1` | 0.1 | the id_token with which K01 goes on with a session |
| `k02.events.v1` | 0.5 | published |
| `k02.scim.v1` | 0.3 | provided by the unit `directory`: the operations for people and the descriptions of the service; those for groups answer `k02.unavailable.not_built` |
| `k02.configuration.v1` | 0.11 | read at the start |
| `k04.registry.v1` | 0.11 | called by the unit `token`: `checkAdmission`, `getVersion`, before an agent works |
| `k03.decision.v1`, `k03.catalogues.v1` | – | called by the unit `token` through [go-trust](../../libs/go-trust/README.md), about administrators and about scopes |
| `k17.privacy.v1`, `k17.events.v1`, `k17.holders.v1` | – | requests of people, by the unit `token` through [go-privacy](../../libs/go-privacy/README.md) |
| `k13.evidence.v1`, `k18.key-service.v1` | – | called through [go-trust](../../libs/go-trust/README.md) |
| `k15.telemetry.v1` | – | names of what the units report to K15, through [go-service](../../libs/go-service/README.md) |

The unit `token` is certified as `k02`, the name every caller checks. A component therefore needs one address, `K02_ADDRESS`, for everything it asks K02, `getFacts` included.

## Run locally

The unit runs in a container with the other units of an installation. It needs K22, K13, K18, a PostgreSQL database of its own and the event transport. It starts and is ready without K03, K04 and K17, because all three need the tokens of K02 first; only changes of agents and the requests of people wait for them.

## Test

`go test ./...` in this directory, with Docker: the tests start PostgreSQL, NATS and Keycloak in containers. K03, K13 and K18 are the stand-ins of [go-trust](../../libs/go-trust/README.md), K17 is that of [go-privacy](../../libs/go-privacy/README.md), K04 is one of the tests here (`src/adapters/registry/registrytest`). Two IDMs play the customer's: a small one in the test process that can say anything, and a real Keycloak with the realm `src/adapters/idm/idmtest/realm.json`, which is set up in the way K02 asks of every IDM.

## Configuration

Besides the settings of every unit ([go-service](../../libs/go-service/README.md)), of the trust kernel ([go-trust](../../libs/go-trust/README.md)), of the database ([go-store](../../libs/go-store/README.md)) and of the event transport ([go-events](../../libs/go-events/README.md)), all with the prefix `MYCELVION_K02_`:

| Variable | Default | Meaning |
|---|---|---|
| `MYCELVION_K02_UNIT` | `token` | Which unit the instance is: `token`, `directory` or `reconciler` |
| `MYCELVION_K02_CONFIGURATION_FILE` | – | File with the configuration of the installation, the same for all units |
| `MYCELVION_K02_ISSUER` | – | Public address of K02, which browsers and the IDM reach as well (see below); it is the issuer in every access token |
| `MYCELVION_K02_K03_ADDRESS` | – | Where K03 decides about administrators of agents; only the unit `token` needs it |
| `MYCELVION_K02_K04_ADDRESS` | – | Where K04 says which agents it has admitted; only the unit `token` needs it |
| `MYCELVION_K02_K17_ADDRESS` | – | Where K17 says whether a legal hold keeps data, and takes confirmations; only the unit `token` needs it |

Four changes of agents run at a time in each instance of the unit `token`; others wait. While one waits for K03, K03 asks K02 back about the person, and this answer needs a connection to the database too. So the unit does not start with `MYCELVION_K02_DATABASE_CONNECTIONS` below eight.

The configuration is a JSON document of the contract [`k02.configuration.v1`](../../contracts/k02-configuration.schema.yaml). It holds no secret:

```json
{
  "areas": ["default"],
  "connections": [{ "id": "staff", "issuer": "https://idm.example.org/realms/staff" }],
  "services": [{ "name": "k09-sharepoint", "scopes": ["read:knowledge", "write:knowledge"] }],
  "audiences": [
    { "name": "k02", "for": ["k03", "k04", "k13", "k17", "k18"] },
    { "name": "k05", "for": ["k02", "k03", "k09", "k10", "k13"] }
  ]
}
```

`audiences` says for which components each one gets tokens, by the name in its certificate. It changes with a release, not with a decision of the operator, and K02 does not start without it, nor without its own entry with `k03`: it asks K03 about the rights of people.

Update the list **before** the units of a new release start: a call that it lacks is refused with `invalid_target`. No command prints it yet (K02 LLD, L02-25). Until then, take it from the descriptions of the release, the files `services/*/unit.json` and `services/*/unit.<part>.json`. Each one whose `calls` is not empty gives an entry: `name` is its `workload`, and `for` has the numbers of the contracts in `calls`, each once. For example, `"calls": ["k02.identity.v1", "k09.retrieval.v1"]` gives `["k02", "k09"]`. Such a list can name components that only take calls without a token; that permits a little more than needed, and nothing is missing.

`services` lists the components that may act without a person, by the name in their certificate. A component that is not listed gets no token of its own.

With several areas, each connection also says which groups lead to which area: `"areas": [{ "group": "<identifier at the IDM>", "area": "works" }]`.

### Giving people a role of the platform

Administrators, auditors and others with a special duty are recognised by a role, such as `policy-admins`; the rules of K03 name them all. A group at the IDM gives such a role to its members:

```json
"roles": [{ "group": "<identifier at the IDM>", "role": "policy-admins" }]
```

It belongs to a connection, like `areas`. With several areas, each entry also names the `area` in which the role holds; for two areas it needs two entries. An IDM whose group has the name of the role as its identifier needs no entry. As soon as one entry gives a role, a group that is only called like it does not give it any more.

### Letting people sign in

Browsers do not reach K02 itself, and they cannot verify its certificate. K01's outer edge passes these paths on to K02, and `ISSUER` is the address of this edge: `/v1/authorize` and `/v1/callback/` for browsers, `/v1/client-keys` for the IDM.

`clients` lists the units of K01 over which people sign in, by the name in their certificate, with the only addresses to which K02 sends a browser back and with what the tokens of people are for at most:

```json
"clients": [
  { "name": "k01", "redirects": ["https://mycelvion.example.org/signed-in"], "scopes": ["read:knowledge", "read:model"] }
]
```

Somebody stays signed in at K01 for 8 hours, or until K01 has needed no token for them for 30 minutes. An organisation can choose less: `"sessions": { "idle_minutes": 15, "hours": 4 }`.

A connection over which people sign in also has `sign_in`:

```json
{
  "id": "staff",
  "issuer": "https://idm.example.org/realms/staff",
  "sign_in": {
    "client_id": "mycelvion",
    "trust_anchor": "-----BEGIN CERTIFICATE-----\n…\n-----END CERTIFICATE-----\n",
    "allowed_groups": ["<identifier at the IDM>"]
  }
}
```

1. The IDM's administrator registers K02 with the redirect address `<ISSUER>/v1/callback/staff` and the keys from `<ISSUER>/v1/client-keys`, and lets the id_token carry the claims that [LLD part 4, 2](../../docs/components/K02-identity/lld-sign-in.md) lists. There is no password to exchange.
2. `trust_anchor` has the certificates of the authority behind the IDM's TLS certificate. K02 trusts no other authority for this IDM. When the IDM moves to another one, nobody signs in until somebody has checked it and changed this text.
3. **The IDM needs a certificate that is signed with ML-DSA, and TLS 1.3 with X25519MLKEM768.** An IDM that has neither gets a TLS proxy of the operator in front of the addresses K02 calls. Part 4 of the LLD, section "Deviations", says why, how, and until when.
4. `allowed_groups` has the groups whose members may use the platform although the IDM does not push them. They come in with their first sign-in or with the listing (see below). Without it, only people whom SCIM has brought can sign in.
5. `subject_claim`, `groups_claim`, `scopes` and `discovery` are for IDMs that differ from the usual, e.g. `"subject_claim": "oid"`.

### Letting the IDM push its people

With SCIM, a change at the IDM has its effect at once: somebody who is disabled there loses their sessions and tokens here. A connection over which the IDM pushes has `scim`:

```json
"scim": {
  "tokens": [{ "hash": "sha256:<64 hexadecimal digits>", "valid_until": "2027-03-31" }],
  "groups": false
}
```

1. An administrator makes the token from 256 random bits and puts only its hash here: `openssl rand -base64 32 | tr -d '\n' | tee token | sha256sum`. The file `token` goes to the IDM's administrator on a safe way and is deleted afterwards. K02 does not start with a token that is valid for more than 90 days. For a change without a gap, two tokens can be valid at once.
2. The IDM's administrator enters the address `<ISSUER>/scim/v2` and the token. K01 passes this path on from its outer door to the unit `directory`.
3. **`externalId` must be the identifier that a sign-in brings** as `subject_claim`, and it must never change: at Microsoft Entra ID that is `objectId`, whose claim is `oid`. Entra ID maps another attribute to `externalId` by itself, so this mapping has to be changed before the first push.
4. `groups` says whether the IDM pushes its groups as well. If it does not, every sign-in brings the groups of a person up to date.
5. Somebody who is pushed may use the platform and needs no allowed group. What the IDM pushes is decided there, by assigning people to the application.
6. After an answer 503 the IDM pushes the same again until it gets another one. If the key `k02.data` is halted in K14, a suspension counts at once all the same; names and new people wait for the end of the halt ([LLD part 4](../../docs/components/K02-identity/lld-sign-in.md), 2).

### Noticing who has left

A sign-in does not say that somebody has left, and a push can get lost. So the unit `reconciler` reads at regular intervals who is still at the IDM. A connection for it has `sign_in` and `listing`:

```json
"listing": { "address": "https://idm.example.org/realms/staff/scim/v2" }
```

1. The IDM needs a directory over SCIM 2.0 that K02 may read. The IDM's administrator gives the client of the sign-in the right to read it; [LLD part 4, 2](../../docs/components/K02-identity/lld-sign-in.md) says how, step by step for Keycloak.
2. **The identifiers must be those of a sign-in.** If the claim for the subject has another one than the `id` in the directory, it has to be there as `externalId`, and the listing has `"subject_attribute": "externalId"`. The groups count by the `value` that the directory gives them.
3. The first comparison brings in everybody who is in one of the `allowed_groups`, and takes over whoever has already signed in. From then on a new group has its effect with the next comparison and not with the next sign-in. From people whom SCIM has brought, a listing only takes away.
4. K02 compares every 15 minutes, or every `interval_minutes` (5 to 60). `scopes` is for an IDM that gives a token for its directory only when it is asked for a scope.

### Saying how far agents may go

`agent_rules` has what an area demands of its agents ([LLD part 5, 4](../../docs/components/K02-identity/lld-agents.md)):

```json
"agent_rules": [
  { "autonomy_ceiling": "supervised", "review_days": 90 },
  { "area": "works", "autonomy_ceiling": "assist", "grace_days": 3 }
]
```

The entry without an area holds for every area that has none of its own. What is missing keeps its default: unattended work is allowed, a review counts for 180 days, and somebody new who oversees an agent has 7 days to show that they can. A lower `autonomy_ceiling` holds at once for every agent of the area, whatever the agent's own entry says. A person can let an agent act for them for 90 days at most (`delegation_days`), and has to confirm a standing delegation after 30 days (`confirmation_days`), or after 7 if their IDM does not tell K02 who has left. Both hold for new delegations.

## Operations

Health as in every unit. These notices in the health report need an administrator although the unit still works:

| Notice | Meaning |
|---|---|
| `evidence of changes` | K13 does not take the entries about people. Their changes are effective already; nobody else hears of them until K13 takes the entries. If the notice says that an entry never waits in the outbox, K13 is not the cause: somebody else has written into the database of K02. Treat it as a security incident |
| `events of changes` | The event transport does not take events. Verifiers still learn within ten seconds from the list what was cut off |
| `key for IDMs` | K18 has not made the key yet with which K02 proves itself at an IDM. K02 asks again every 10 seconds; until then nobody can finish a sign-in |
| `sign-in over <connection>` | K02 cannot read the metadata or the keys of this IDM, or does not accept them. Nobody signs in over it; everything else works |
| `answers of <connection>` | In the last hour somebody could not sign in because of the connection, and usually only an administrator can change that. Either the IDM does not accept K02 as its client, or its answer cannot be used: `id_token`, `auth_time`, `subject`, `groups` or `unusable`. With a new connection it is most likely `auth_time`: some IDMs send this claim only when an administrator adds it. After an emergency rotation of `k02.external-token` an IDM may not accept K02 until it reads the new key; if people can sign in again, there is nothing to do. The run leads to the log line, which says exactly what is wrong. One such sign-in is enough, and it stays for an hour, because the next person may have no trouble. The notice is that of the instance where it happened |
| `SCIM of <connection>` | The last token of this IDM ends within 14 days, or has ended. After the end K02 takes nothing from this IDM, so somebody who is disabled there keeps their access here until the token is changed |
| `catalogues` | K03 has not said yet which scopes there are. Nobody can create an agent or change what it is allowed; everything else works. K02 asks again every two seconds |
| `data requests` | A request of a person cannot be carried out, for example because K13 or K17 does not answer. Nothing is lost; K02 tries again every five seconds |
| `erasures from before a restore` | People whom K02 has erased can be in its database again, usually after a backup was put back. The text says how many are left, or that K17 does not answer. K02 works in the meantime and can still show their names |
| `comparison with <connection>` | The last comparison with this IDM has failed, or has left out people or groups. Until one succeeds, K02 learns from this IDM who has left only by a push. The text says why, see below |

Each says when and why. Nothing has to be repeated by hand: K02 tries again by itself, and people sign in again. K15 raises the alert `UnitNeedsAdministrator` when a notice is there for ten minutes.

What the notice `comparison with <connection>` can say:

| Text | What to do |
|---|---|
| `token for its directory: …` | The IDM does not take K02's statement (see `sign_in`), or does not let the client have a token of its own |
| `… status 401` | The token is not good for the directory. At Keycloak the mapper for the audience is missing or has another address |
| `… status 403` | K02 may not read people or groups there |
| `… status 404` | There is no directory at the address. At Keycloak it is switched on for each realm |
| `the listing of the IDM names nobody` | K02 does not believe it, because that would take the platform from everybody. At Keycloak the client has only the right to search |
| `… see subject_attribute in the configuration` | The listing has other identifiers than the sign-ins (step 2 above) |
| `groups of the configuration that the IDM does not have: …` | Their members stay in them for 24 hours. Then a group that leads to an area or lets people in takes that away. Correct the identifier in the configuration, or remove it |
| `people not compared, because …` | Those people keep what they have. The text says how many and why |

When somebody cannot sign in, K01 learns only what the person can do now. The log line `sign-in refused` has the reason and the run (level `WARN` when an administrator has to do something about the connection), the evidence entry `k02.sign-in` the same; [LLD part 4, 3](../../docs/components/K02-identity/lld-sign-in.md) explains each reason. The line `sign-in not possible` means that something K02 needs did not answer, or that the IDM does not accept K02 as its client; the error in the line says which. A person who sees a page of K02 itself finds the run on it.

The sessions of a person are over as soon as K02 learns that the IDM has suspended them. Restarting K02 ends none, because sessions are in the database.

When the IDM reports an error of a push, it also shows the reason: K02 answers in the form of SCIM, with a sentence that names the attribute. Two answers have a cause outside the request. 503 means that K02 cannot work at the moment: the database or K18 does not answer, or the entries about earlier changes have waited for K13 for more than five minutes. The IDM repeats the push, and nothing is lost. 409 for a new person means that the IDM has pushed somebody with this `externalId` before.

Somebody whom K02 has erased for a request comes back as somebody new if the IDM still names them. Remove them there first.

**After restoring a backup** the names of people who were erased since are readable again. Nobody has to look for them: K02 asks K17 at every start which erasures it has confirmed, and carries out again those that its database does not know. It is done when the notice `erasures from before a restore` is gone from the health report; whom a legal hold protects stays until the hold ends, without this notice. K17 can only name what its own database has. If that one was lost or put back too, the data protection officer has to open the missing requests again. The entries `k02.person` do not help with that: they belong to no area, so nobody finds them with `audit.read`.

Changes of agents need three other components:

| What does not answer | What K02 does |
|---|---|
| K03 | The owner and the responsible person go on with their agents. An administrator, and who wants to see what not everybody sees, gets `k02.halted.provider` |
| K04 | No agent is switched on, and none at work is changed: `k02.halted.provider`. Switching off needs no K04 |
| K13 | `k02.halted.evidence` for every change |

A component that gets no token learns only an error of OAuth. The reason is in the log line of the request, e.g. `no token: not_listed`, and in the evidence entry `k02.token.exchange`; [LLD 5.4](../../docs/components/K02-identity/lld.md) explains each reason.

## Security notes

- Names and e-mail addresses are in the database only in sealed form, under a data key per person that K18 wraps. Events and evidence have pseudonyms only; logs and what K15 gets have not even these.
- A person is known by issuer and immutable subject. The same e-mail address with another subject is another person.
- A sign-in never brings back somebody whom SCIM, the reconciler or an administrator has suspended or removed.
- Only K17 gets the names of a person, for a request of that person and with the purpose for it. An erasure is proven before it counts, and nothing is erased while K17 cannot say whether a legal hold keeps it.
- A change that takes the platform away from somebody cuts off all their tokens in the same transaction.
- Nobody loses the platform because an IDM does not answer or gives an unclear answer, and a listing that names nobody is not believed.
- The unit `directory` takes requests without a certificate, because no IDM has one of the platform. Only the bearer token of a connection opens it, and a token sees only the people of its own IDM. A certificate of a component opens nothing here.
- The token of an IDM is at the IDM only. K02 has its hash, so neither the configuration nor the database gives anybody the means to push.
- To find somebody by their user name, the database has a keyed hash of it, under a data key of its own that K18 wraps. The names themselves are only in the sealed document.
- The key of the tokens never leaves K18. A token is signed, then recorded in K13, and only then given out.
- A component can only exchange a token that was made out to it, and the new one is never worth more.
- The values that a browser carries through a sign-in are random and good once, and the database has only their hashes. Only the browser that began a sign-in can finish it, and it goes back only to an address of the configuration.
- No code leaves before the sign-in is in the evidence chain.
- The id_token stands for the session and is worth something only to the unit of K01 that it is made out to. K01 keeps it sealed and never gives it to a browser. K02 looks up the session, the person and their cut-off for every token.
- A code that comes a second time ends the session it began. There are no refresh tokens.
- K02 takes from an IDM only what the pinned channel brings and what holds against the checks of LLD part 4, 1. It drops the IDM's tokens of a sign-in at once. The unit `reconciler` has a token of its own for the directory of the IDM, only in memory and only to read.
- Only people decide about agents. A token that names an agent is refused at every one of these operations.
- An agent that somebody may not see looks the same as one that does not exist.
- A decision about an agent has its entry in the evidence chain before it takes effect. Switching an agent off also cuts off its tokens, in the same transaction.
- K02 asks K03 with a token that it makes itself for the person behind the request, by the same rules and with the same entry as for every other component.
- RS256 is accepted in id_tokens of the IDM and nowhere else; it is a registered exception (LLD part 4, "Deviations").
