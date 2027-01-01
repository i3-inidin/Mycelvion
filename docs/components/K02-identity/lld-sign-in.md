# K02 Identity: low-level design, part 4: sign-in of people

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md), above all 5.1 (overview of a sign-in) and 7.3 (configuration) |
| **Part 6** | [lld-provisioning.md](lld-provisioning.md), above all 6.2 (just-in-time provisioning) |
| **Decisions** | [ADR-0004](../../decisions/ADR-0004.md) (identity from the customer's IDM), [ADR-0018](../../decisions/ADR-0018.md) (post-quantum), [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0041](../../decisions/ADR-0041.md) (libraries) |
| **Contracts** | [`k02-identity.openapi.yaml`](../../../contracts/k02-identity.openapi.yaml), [`k02-id-token.schema.yaml`](../../../contracts/k02-id-token.schema.yaml), [`k02-configuration.schema.yaml`](../../../contracts/k02-configuration.schema.yaml) |

The customer's IDM alone says who somebody is. K02 asks it, checks the answer and keeps no password, no second factor and no account of its own.

---

## 1. Connection to an IDM

K02 is a client of the IDM over OpenID Connect: authorization code flow, PKCE (S256), and a signed statement (`private_key_jwt`, RFC 7523) instead of a password for K02. The part is written on the standard library and [`go-jose-pq`](../../../libs/go-jose-pq/README.md); no further library is needed.

**Pinned channel.** The configuration names the issuer and the trust anchor: the certificates of the only authorities whose word K02 takes for the IDM's TLS certificate. The authorities that an operating system trusts do not count. TLS 1.3 with X25519MLKEM768, no redirects, 5 s per request, at most 1 MiB per answer.

**Metadata and keys.** K02 reads both every 5 minutes, and at once when a token names a key it does not know. It leaves out keys that are not for signatures, that it cannot verify with, or that have no identifier (`kid`). The metadata must name exactly the configured issuer, have only addresses with `https`, and support what K02 does. While the last reading has failed, **nobody signs in over this connection**: K02 does not go on with what it read earlier, because that may have changed. It tries again every 10 seconds. The health report says since when and why, and K02 does all its other work.

**What ties an answer to its question.** Every attempt has its own `state`, `nonce` and PKCE verifier. Every connection has a redirect address of its own, and the answer must name the issuer (parameter `iss`, RFC 9207) if the metadata say that this IDM names it. So one IDM cannot answer for another.

**What K02 checks in the id_token**, and the reason that the log and the evidence chain show when it does not hold:

| Reason | What is wrong |
|---|---|
| `idm_refused` | The IDM has not signed the person in, or does not take its own code any more |
| `other_idm` | The answer comes from another issuer than the one that was asked |
| `id_token` | Signature, algorithm, issuer, audience (K02 alone), `azp`, `nonce`, `exp`, `iat` or `nbf`; an extension that K02 does not know (`crit`); another kind of token |
| `auth_time` | The claim `auth_time` is missing or lies in the future |
| `sign_in_time` | The person signed in longer ago than the caller allows (`max_age`), or not anew although the caller asked for it (`prompt=login`) |
| `subject` | The claim with the immutable identifier is missing |
| `groups` | The groups are no list, or the IDM only says where to find them because there are too many |

K02 needs `auth_time` from every IDM: cut-offs compare the time of the sign-in (part 6, 6.4), and sensitive steps need a fresh one. An IDM that does not tell it is refused (`auth_time`), and an administrator learns of it (section 3), because signing in again does not help. K02 does not take the time of the token instead.

If the IDM cannot be asked or does not accept K02 as its client, that is no refusal of the person, so there is no entry, and the log has the IDM's error. K01 gets `temporarily_unavailable` when the IDM cannot be asked, and `server_error` when it does not accept K02, because then trying again does not help (section 3).

**Keys for the IDM.** K02 signs its statement with `k02.external-token` in K18. K18 makes this key only on request, so K02 asks for it as soon as there is a connection for sign-in, again and again until it is there; the health report says so (`key for IDMs`). The public keys are at `/v1/client-keys`. An IDM that reads them there (`jwks_uri`) notices a rotation, every 30 days, by itself.

## 2. What the administrator of the IDM sets up

| Setting | Value |
|---|---|
| Kind of client | Confidential, authorization code flow with PKCE (S256); no other flow, except client credentials if the reconciler reads the directory |
| Redirect address | `<address of K02>/v1/callback/<id of the connection>`, exactly this one |
| How K02 proves itself | Signed JWT (`private_key_jwt`) with ES256; keys from `<address of K02>/v1/client-keys`. Copied keys stop working with the next rotation |
| Subject | A claim that never changes and is never given to somebody else (part 1, 3.1) |
| Claim `groups` | The **immutable identifiers** of all groups of the person, nested ones included; no names, because names change |
| Claim `auth_time` | When the person signed in. Some IDMs send it only when an administrator adds it |
| Claims `name`, `preferred_username`, `email` | What people see of each other; none of them identifies anybody |

The administrator gives the operator the issuer, the name of the client and the certificate of the authority behind the IDM's TLS certificate. The operator writes them into K02's configuration (part 1, 7.3).

**For the reconciler** (part 6, 6.3) the same client may also read the directory of the IDM over SCIM 2.0:

| Setting | Value |
|---|---|
| Token | Client credentials, with the same signed statement as in a sign-in; good for the directory and nothing else |
| Rights | Read people and groups; no right to change anything |
| A person | `id` or `externalId` is the identifier that a sign-in brings, `active` says whether they may sign in, `groups` has all groups, those above a group included |
| A group | Its `value` in the list of a person is the identifier that a sign-in brings in the claim `groups` |
| No longer there | A question about one person or one group by its identifier is answered with 404, or a search with an empty list |

**For a push** (part 6, 6.1) the IDM gets the address `<address of K02>/scim/v2` and a token. After an answer 503 it has to push the same again, and must not give up after a few attempts: K02 cannot do everything at the moment, and the rest comes only with the repetition. A suspension may count already then. While the key of the names is halted, K02 takes the platform from the person at once and still answers 503 (part 1, 8). The same push twice does no harm.

**Keycloak.** Its own claim for groups has paths, which change when somebody renames a group. Instead, each group gets an attribute with its identifier, and a mapper of the type "User Attribute" with aggregated values writes this attribute of all groups, and of the groups above them, into the claim `groups`. For Active Directory and LDAP the group mapper of the user federation fills the attribute with `objectGUID` or `entryUUID`.

Keycloak has a SCIM service for the reconciler (checked with 26.8):

- "SCIM API" is switched on in the settings of the realm. The address is `<issuer>/scim/v2`.
- The client has a service account and a mapper of the type "Audience" with exactly this address. The role `view-users` of `realm-management` is given to the service account **and** is in the scope of the client, while "Full scope allowed" is off. So a token for the directory can do nothing else. The client does not get the scope `kc-admin-api`, which Keycloak has asked for since 26.8.2 at its interface for administrators: K02 does not use that interface.
- The service knows a group only by the ID that Keycloak has given it. So the attribute behind the claim `groups` has this ID, also for a group from Active Directory or LDAP. Only the groups that K02's configuration names need the attribute.
- It lists people from Active Directory and LDAP once Keycloak has imported them. For them `externalId` is mapped to the attribute with `objectGUID` or `entryUUID`, and the configuration says `"subject_attribute": "externalId"`.
- It does not say about people with an administrative role in Keycloak whether they are active. K02 compares them with nothing and reports how many there are. Whoever administers Keycloak therefore does so with another account than the one they use Mycelvion with.

The tests of K02 set up a real Keycloak in this way.

## 3. The way of a sign-in

K02 is the OpenID provider of K01 and of nobody else: authorization code flow with PKCE (S256), pushed requests (RFC 9126), and a code that is bound to K01's key (RFC 9449, 10).

```mermaid
sequenceDiagram
  participant B as Browser of the person
  participant K01 as K01 access
  participant K02 as K02
  participant IDM as Customer IDM
  K01->>K02: POST /v1/par (redirect address, scope, state, PKCE, key), mTLS
  K02-->>K01: request_uri
  K01-->>B: redirect to K02
  B->>K02: GET /v1/authorize (request_uri)
  K02-->>B: cookie, redirect to the IDM
  B->>IDM: sign-in
  IDM-->>B: redirect to K02 with a code
  B->>K02: GET /v1/callback/<connection> (code, state, iss)
  K02->>IDM: code, PKCE, signed statement
  IDM-->>K02: id_token
  K02->>K02: checks of section 1, directory, may the person sign in?
  K02->>K13: every earlier change of the directory, then k02.sign-in
  K02-->>B: redirect to K01 with a code
  B->>K01: code, state, iss
```

**What K01 may ask for** is in the configuration (part 1, 7.3): the redirect addresses, compared character by character, and the scopes of the tokens. The client is the component in the certificate. K02 refuses a parameter that it does not know, because ignoring it would look like agreement. K01 names the connection (`idp_hint`) if there are several; without a name the first one counts. A name that the configuration does not have is usually a wrong link of a person, so its refusal has a code of its own (`k02.invalid.connection`), and K01 raises no alert.

**Values in the browser.** Three values pass through it: the `request_uri` (good for 60 s), the `state` for the IDM (10 min) and the code (60 s). Each is random and good once. K02's database has only their hashes, and what belongs to a value goes with its first use. So neither a second click nor a copied address continues a sign-in.

**The same browser.** `authorize` sets a cookie (`__Host-`, `HttpOnly`, `Secure`, `SameSite=Lax`, 10 min), and `callback` wants it back. Otherwise somebody could begin a sign-in in their own browser and let another person finish it.

**Fresh sign-in.** For steps that need one, K01 sends `max_age`, `prompt=login` or both. K02 passes them on to the IDM and checks the result itself, because the browser could remove them: the person must have signed in within `max_age`, and with `prompt=login` after the attempt began (tolerance 30 s).

**Who may sign in.** When the IDM has said who somebody is, the directory decides. The reasons are in the log and in the evidence entry `k02.sign-in`; K01 learns only the error:

| Reason | Who does not get in | Error for K01 |
|---|---|---|
| `idm_refused` | Whom the IDM has not signed in | `access_denied` |
| `not_allowed` | Somebody new who is in none of the allowed groups (part 6, 6.2), and somebody who once came in over them and is in none any more | `access_denied` |
| `inactive` | Somebody who is suspended or has left | `access_denied` |
| `no_area` | Somebody whose groups lead to no area (part 1, 3.3) | `access_denied` |
| `sign_in_time` | Somebody who signed in at the IDM too long ago | `login_required` |
| `cut_off` | Somebody who signed in at the IDM before their access was cut off (part 6, 6.4) | `login_required` |
| `other_idm`, `id_token`, `auth_time`, `subject`, `groups`, `unusable` | Nobody can tell: the IDM's answer cannot be used, and an administrator has to look at the connection | `server_error` |
| `other_browser` | A browser that has not begun this sign-in. It stays at a page of K02, because the sign-in belongs to somebody else | None |

**Who tells the administrator.** A single `server_error` raises no alert at K01, because everybody can write an error into the address of their own browser; it takes five in 15 minutes (K15 LLD 3). At a small organisation nobody else may try for hours. So K02 says it itself, after the first one: for `id_token`, `auth_time`, `subject`, `groups` and `unusable`, and when the IDM does not accept K02 as its client, it has a notice in its health report for an hour, and K15 raises an alert after ten minutes (`UnitNeedsAdministrator`). K02 has these answers from the IDM directly, so nobody without an account there can bring them about. Somebody with an account can cause `unusable`, with a name that the directory does not take, or `id_token`, with the code of another attempt if the IDM does not enforce PKCE. That gives a warning and nothing else. `other_idm` is not among them, because it can come from a changed address. The notice names the connection, the reason and the run, never the person. It has only the newest reason: a later one of another kind covers it until the next sign-in fails, and the log has them all. After an emergency rotation of `k02.external-token` an IDM may not accept K02 until it reads the new key. That ends by itself: when people can sign in again, there is nothing to do.

After `login_required` K01 starts again with `prompt=login`. If K13, K18, the database or the IDM does not answer, nobody is refused: K01 gets `temporarily_unavailable`, and because nothing was decided there is no entry. There is none either when the IDM does not accept K02 as its client, but K01 gets `server_error`.

**While the key of the names is halted** in K14 (`k02.data`, scope `key`), K18 answers `k18.halted.halt`. The people who can end the halt have to be able to sign in, so somebody whom K02 knows comes in without it. K02 checks everything in the table as always, because state, groups, areas and cut-offs need no key. It only keeps the names that it had: the entry `k02.sign-in` has `names_kept: key_halted`, also when the sign-in ends with a refusal, and the log a warning. The next sign-in after the halt brings the names up to date. Until then the export for a person (part 1, 3.7) may have old ones; during the halt nobody can open them at all. Somebody new gets `temporarily_unavailable` with the mark of a halt (below), because K02 could neither keep their names nor find them again. Every other failure of K18 stops the sign-in.

**A halt is not a short fault.** When an error of the class `halted` stopped the sign-in, K02 adds `error_class=halted` to `temporarily_unavailable`, and K01 tells the person that the platform is paused instead of asking them to try again in a few minutes. An IDM that does not answer has no such mark. There is no more than the class: which component has halted is for the operator, and K02 shows no problem to somebody without a certificate; the code is in K02's log under the same run. Anybody can write the mark into the address of their own browser, so it only chooses between two texts. A refusal never has it. Where K02 knows no client to go back to, its own page says that the platform is paused.

**Order.** The directory takes over what the IDM says. Then K02 waits until K13 has every earlier change of the directory, keeps the code, writes `k02.sign-in`, and only then sends the browser on. No code leaves without its entry.

**One run.** Everything from the first call to the last redirect belongs to the run that K01 names in `pushAuthorization`, although a browser and an IDM are in between.

**Paths for browsers.** Browsers cannot verify certificates with ML-DSA, and K02 has no outer edge of its own. K01's edge passes `/v1/authorize` and `/v1/callback/` on to K02, for the IDM also `/v1/client-keys`. The setting `ISSUER` of K02 is the address of this edge.

## 4. Sessions

A session is the time in which K01 gets access tokens for somebody who has signed in, without asking them again.

**Begin.** K01 redeems the code at `/v1/token` within 60 s. K02 accepts it only from the unit that asked for the sign-in, with the same redirect address, the PKCE verifier and a proof of the key that the request named. K01 gets an access token for itself and an **id_token**.

**The id_token stands for the session** (contract `k02.id-token.v1`). It has the pseudonym of the person, their areas, when and how they signed in, and the id of the session, but no name. K01 hands it in at `/v1/token` as `subject_token` and gets an access token for the component it is about to call. This is how "K01 exchanges again with its session" (part 1, 4.2) works:

- K02 takes an id_token only from the unit it is made out to, which the certificate proves. So every instance of this unit can go on with a session, and a stolen id_token is worth nothing.
- An id_token is no access token: its type is `JWT`, and no component accepts it. K01 keeps it sealed in its own session store and never gives it to a browser.
- **Its signature holds longer than the session.** The key is `k02.access-token`. After a planned rotation K18 lets the replaced version verify for two more days (`keep_days` in [`k18-key-rules.yaml`](../../../contracts/k18-key-rules.yaml), K18 LLD 4.7), and a session lives 8 h at most, so no rotation ends one. After an emergency rotation, a halt of the key, K18 no longer publishes the locked version. An instance of K02 forgets it with its next look at the keys, within a minute, or within five while K18 does not answer. From then on the version verifies nothing: every session with an id_token by it ends, and people sign in again. That is intended. The new version signs at once, so an instance can meet a key that it has not read yet. It then asks K18 again before it refuses anybody, and if K18 does not answer, that is a halt and no end of the session. The same holds for the subject token of an exchange (part 1, 5.4).
- K02 looks up the session, the state of the person, their areas and their cut-off every time. The new token has the time of the sign-in, so a cut-off (part 6, 6.4) ends it like every other one.
- Somebody with several areas works in one of them at a time, and K01 names it. Without a name it is the first one in alphabetical order.

**End.** A session ends with the first of these:

| When | How |
|---|---|
| It has ended at K01: the person signs out or signs in anew, or its time is over there | K01 calls `endSession` for every end and forgets its tokens. A question of K01 can still be under way when the time is over there; without the call, its token would keep the session here |
| K01 has needed no token for 30 min | K02 counts from the last token |
| 8 h after its begin | However much it is used |
| The person is suspended, has left, or was cut off | K01 gets no token any more; after a cut-off the person signs in again |
| Its code comes a second time | Two have had the code, and nobody can tell who of them began the session (RFC 6749, 4.1.2) |

The operator can choose less than 30 min and 8 h, never more (part 1, 7.3).

**What K01 knows about the end.** Every answer with a token of a session says in `session_idle` how many seconds the session goes on without another token, from this request on. The latest end is `exp` in the id_token. So K01 can warn the person in time and take personal content off the screen when the session is over. `session_idle` is in the answer and not in the id_token, because the operator can change it while a session lives. The setting at the time of the next request counts, not the one that K01 heard before: after a restart of K02 with a shorter time, a session that has rested for longer is over at once.

An access token that K01 already has runs out within 5 min. It is bound to a key that only K01 has, and K01 drops it.

**What proves the sign-in.** With a session K02 keeps the SHA-256 of the id_token of the IDM, the time of the sign-in, and how it was made (`acr`, `amr`). The id_token itself is dropped as soon as it is checked. A delegation or a standing order refers to this hash (part 1, 3.2). A session that began before K02 kept it proves no sign-in; the person signs in anew.

**What K02 does not limit.** Somebody can have several sessions at once, one per browser; each ends by itself. Refresh tokens do not exist, neither from the IDM nor from K02 (ADR-0020).

**Sessions at the IDM** are the IDM's own affair. Signing out of Mycelvion does not sign anybody out there, and the next sign-in may need no password; K01 sends `prompt=login` when it must. When somebody signs out at the IDM, a session here goes on until its end. When they lose their access there, SCIM or the reconciler says so (part 1, 6), and their sessions are over.

## 5. Deviations

Classical algorithms towards an external party (guideline 7.6):

| Exception | External party | Why | Where its use shows | Review |
|---|---|---|---|---|
| K02 **verifies** RS256 with RSA keys of at least 2,048 bits in id_tokens, and ES256, ES384 and EdDSA. It never signs with RSA. ML-DSA-65 is accepted as well | The customer's IDM | IDMs sign with RSA by default and none is known to offer ML-DSA | Field `algorithm` of the log line `signature of the IDM accepted`, which K15 gets as well | 30 Jun 2027 |
| K02 **signs** its statement for the IDM with ES256 (`k02.external-token`) | The customer's IDM | IDMs do not verify ML-DSA | K18 records every use of the key | 30 Jun 2027 |

What the design foresees and K02 cannot do yet:

| Difference | Why | Until |
|---|---|---|
| The IDM must show K02 a certificate that is signed with ML-DSA | A process built with Go 1.27 that reaches PostgreSQL with post-quantum certificates cannot accept classical ones anywhere else. For an IDM that has only a classical certificate, the operator puts a TLS proxy in front of the addresses that **K02** calls (metadata, keys, token): it has a certificate for the IDM's host name from an authority of the operator, which is then the trust anchor, and it checks the IDM's own certificate. The proxy sees what K02 and the IDM say to each other and needs the same protection as K02. Browsers do not go through it | Go 1.28, then classical certificates per connection as a registered exception |
| Microsoft Entra ID and Google cannot be connected directly, neither for the sign-in nor for the reconciler | Entra ID takes only RSA signatures or a shared secret from its clients. Google takes only a shared secret and tells neither when somebody signed in nor their groups. K18 has no RSA keys, and its contract for secrets does not know K02 | Decided, and built with K18 |
| Nobody can see or end the sessions of somebody else, and people cannot see their own | K01 has no view for it. Until then, suspending somebody at the IDM ends all their sessions | K01 has the view, with an operation for it |
| No SAML, no groups over an API of the IDM | One piece after the other | They are built |

## 6. Open points

| No. | Point | Proposal |
|---|---|---|
| L02-19 | After a restore of its database K02 does not compare it with the evidence chain. Sessions that people have ended and suspensions count again as they were in the backup, also when the chain has their end; the comparison with the directory (part 1, 6.3) finds only people who are disabled there. The same will hold for delegations and standing orders | At its start K02 looks for its own entries since the backup, as K05, K09, K18 and K19 do, and ends again what they ended. Until then people do it ([Restore from a backup](../../operations/restore.md), 3) |
