# K02 Identity: low-level design, part 4: sign-in of people

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.1 (connection to an IDM over OpenID Connect built) |
| **Part 1** | [lld.md](lld.md), above all 5.1 (overview of a sign-in), 6.2 (just-in-time provisioning) and 7.3 (configuration) |
| **Decisions** | [ADR-0004](../../decisions/ADR-0004.md) (identity from the customer's IDM), [ADR-0018](../../decisions/ADR-0018.md) (post-quantum), [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0041](../../decisions/ADR-0041.md) (libraries) |
| **Contracts** | [`k02-identity.openapi.yaml`](../../../contracts/k02-identity.openapi.yaml), [`k02-configuration.schema.yaml`](../../../contracts/k02-configuration.schema.yaml) |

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
| `sign_in_time` | The claim `auth_time` is missing, lies in the future, or is older than the caller allows (`max_age`) |
| `subject` | The claim with the immutable identifier is missing |
| `groups` | The groups are no list, or the IDM only says where to find them because there are too many |

K02 needs `auth_time` from every IDM: cut-offs compare the time of the sign-in (part 1, 6.4), and sensitive steps need a fresh one. An IDM that does not tell it is refused; K02 does not take the time of the token instead.

If the IDM cannot be asked or does not recognise K02, that is no refusal of the person: the sign-in ends with `503 k02.unavailable.provider`, and the log has the IDM's error.

**Keys for the IDM.** K02 signs its statement with `k02.external-token` in K18. The public keys are at `/v1/client-keys`. An IDM that reads them there (`jwks_uri`) notices a rotation, every 30 days, by itself.

## 2. What the administrator of the IDM sets up

| Setting | Value |
|---|---|
| Kind of client | Confidential, authorization code flow only, PKCE with S256 |
| Redirect address | `<address of K02>/v1/callback/<id of the connection>`, exactly this one |
| How K02 proves itself | Signed JWT (`private_key_jwt`) with ES256; keys from `<address of K02>/v1/client-keys`. Copied keys stop working with the next rotation |
| Subject | A claim that never changes and is never given to somebody else (part 1, 3.1) |
| Claim `groups` | The **immutable identifiers** of all groups of the person, nested ones included; no names, because names change |
| Claim `auth_time` | When the person signed in. Some IDMs send it only when an administrator adds it |
| Claims `name`, `preferred_username`, `email` | What people see of each other; none of them identifies anybody |

The administrator gives the operator the issuer, the name of the client and the certificate of the authority behind the IDM's TLS certificate. The operator writes them into K02's configuration (part 1, 7.3).

**Keycloak.** Its own claim for groups has paths, which change when somebody renames a group. Instead, each group gets an attribute with its identifier, and a mapper of the type "User Attribute" with aggregated values writes this attribute of all groups, and of the groups above them, into the claim `groups`. For Active Directory and LDAP the group mapper of the user federation fills the attribute with `objectGUID` or `entryUUID`. The tests of K02 set up a real Keycloak in this way.

## 3. Deviations

Classical algorithms towards an external party (guideline 7.6):

| Exception | External party | Why | Where its use shows | Review |
|---|---|---|---|---|
| K02 **verifies** RS256 with RSA keys of at least 2,048 bits in id_tokens, and ES256, ES384 and EdDSA. It never signs with RSA. ML-DSA-65 is accepted as well | The customer's IDM | IDMs sign with RSA by default and none is known to offer ML-DSA | Field `algorithm` of the log line `somebody has signed in at the IDM` | 30 Jun 2027 |
| K02 **signs** its statement for the IDM with ES256 (`k02.external-token`) | The customer's IDM | IDMs do not verify ML-DSA | K18 records every use of the key | 30 Jun 2027 |

What the design foresees and K02 cannot do yet:

| Difference | Why | Until |
|---|---|---|
| The IDM must show K02 a certificate that is signed with ML-DSA | A process built with Go 1.27 that reaches PostgreSQL with post-quantum certificates cannot accept classical ones anywhere else. For an IDM that has only a classical certificate, the operator puts a TLS proxy in front of the addresses that **K02** calls (metadata, keys, token): it has a certificate for the IDM's host name from an authority of the operator, which is then the trust anchor, and it checks the IDM's own certificate. The proxy sees what K02 and the IDM say to each other and needs the same protection as K02. Browsers do not go through it | Go 1.28, then classical certificates per connection as a registered exception |
| Microsoft Entra ID and Google cannot be connected directly | Entra ID takes only RSA signatures or a shared secret from its clients. Google takes only a shared secret and tells neither when somebody signed in nor their groups. K18 has no RSA keys, and its contract for secrets does not know K02 | Decided, and built with K18 |
| No SAML, no groups over an API of the IDM, no `max_age` from K01 | One piece after the other | They are built |
