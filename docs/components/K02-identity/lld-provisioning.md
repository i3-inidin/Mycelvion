# K02 Identity: low-level design, part 6: provisioning and revocation

| | |
|---|---|
| **Status** | Draft |
| **Part 1** | [lld.md](lld.md), above all 3.1 (identities), 7.3 (configuration) and 8 (failure cases) |
| **Decisions** | [ADR-0004](../../decisions/ADR-0004.md) (identity from the customer's IDM), [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0026](../../decisions/ADR-0026.md) (reporting line) |
| **Contracts** | [`k02-scim.openapi.yaml`](../../../contracts/k02-scim.openapi.yaml), [`k02-identity.openapi.yaml`](../../../contracts/k02-identity.openapi.yaml), [`k02-events.asyncapi.yaml`](../../../contracts/k02-events.asyncapi.yaml), [`k02-configuration.schema.yaml`](../../../contracts/k02-configuration.schema.yaml) |

The sections have the numbers that they had in part 1. Every other number, such as 7.3, is a section of part 1.

---

## 6. Provisioning and revocation

### 6.1 SCIM server

Contract [`k02.scim.v1`](../../../contracts/k02-scim.openapi.yaml): `/scim/v2/Users`, `/Groups`, `/ServiceProviderConfig`, `/Schemas`, `/ResourceTypes`; PATCH; filter `eq` on `userName` and `externalId` of people, `externalId` and `displayName` of groups; no bulk in stage 1.

- **Authentication:** one bearer token per IDM connection, valid for at most 90 days. An administrator makes it from at least 256 random bits and gives it to the IDM; K02 has only its SHA-256, in the configuration (7.3), so nobody but the IDM holds it. Two may be valid at once while one takes the place of the other, and the health report says when the last one ends. The IDM reaches K02 through the outer door of K01 ([K01 LLD part 4](../K01-access/lld-edge.md), 5); an IP allowlist belongs in front of it.
- **People:** `externalId` → `idm_subject`, mandatory and never changed, because a changed subject is another person (3.1). `userName`, `displayName` and the primary address → names. `active=false` → `suspended`; DELETE → `deprovisioned`, and their groups end. K02 ignores and does not keep any other attribute; its answer shows what it has kept. The SCIM `id` of a person is the pseudonym.
- **Search:** names are in the database only in sealed form. A keyed index, under a data key of its own, finds a `userName`.
- **Known already:** somebody who came in with a sign-in is taken over. A PATCH without `active` does not take over somebody whom a listing has suspended (6.3), because the listing could not end that any more; their names count all the same. Somebody who has left comes back under the same pseudonym, without the groups they had. For somebody whom SCIM keeps already a second POST is refused (409): two people with the same `externalId` must never become one.
- **Groups:** by `externalId`, the IDM's immutable identifier, the same that a sign-in brings in its claims. The area comes from a group mapping (`group → area`) per installation. The configuration says whether the IDM pushes its groups; if it does not, every sign-in brings the groups of a person up to date, because nobody else would. A change with an unknown member has no effect at all. A deleted group ends all its memberships at once: here the IDM says so, while a listing (6.3) only does not mention it.
- **Initial load:** SCIM bulk (`/Bulk`, RFC 7644 3.7) is offered from stage 2; in stage 1 the first load of large tenants runs through the reconciler, which is not rate-limited by SCIM push cycles.
- Extension `urn:mycelvion:params:scim:schemas:extension:1.0:User` is read-only (pseudonym, areas).
- Reporting line (ADR-0026): the enterprise extension's `manager.value` (SCIM, RFC 7643 4.3), the SCIM `id` of the manager, is their pseudonym; the reconciler also reads Microsoft Graph `manager` or Google `relations`. A manager outside the installation is ignored.

### 6.2 Just-in-time provisioning

**IDM types.** K02 speaks OIDC and SAML only. Active Directory and plain LDAP connect through the **bundled Keycloak as broker** (LDAP user federation), which speaks OIDC to K02 and passes `objectGUID` or `entryUUID` as the immutable subject; K02 has no LDAP client of its own.

If an IDM does not support SCIM (or as a supplement), a person who signs in and is in an allowed group is created on the fly. The configuration names these groups per connection; without them a sign-in brings nobody new. Groups are taken from the token's `groups` claim or read via the IDM's API. As long as neither SCIM nor the reconciler keeps a person current, every sign-in does: it brings the groups up to date, and somebody who is in no allowed group any more cannot sign in. JIT never re-activates a `suspended` or `deprovisioned` person; that requires SCIM or the reconciler. No operation lets an administrator do it (L02-17).

**Who keeps a person** follows from who brought them and from the configuration. Whom SCIM has brought, SCIM keeps. With a listing (6.3), the first comparison takes over everybody else, and the reconciler keeps them. If `scim` or `listing` is taken out of the configuration, the sign-ins keep these people again. About somebody whom the reconciler keeps, a sign-in changes nothing: a new group has its effect with the next comparison.

### 6.3 Reconciler

**Capability classes per IDM connection.** Class **A** offers SCIM or a user listing (Entra ID, Google, Keycloak): K02 sees a leaver and the rules below apply. Class **B** offers sign-in only: standing delegations and standing orders are allowed only with a review that needs a fresh sign-in at most every 7 days, or are disabled per installation. The class is shown to the person when they delegate.

**What it reads.** The reconciler reads the directory of the IDM over SCIM 2.0 (RFC 7644), where the IDM is the server. It uses the pinned channel of the connection and a token that the IDM gives K02 for its signed statement ([part 4](lld-sign-in.md), 1 and 2). It never writes there. Every 15 minutes (configurable 5–60) it lists all people with their groups and brings the directory in line:

| At the IDM | In the directory |
|---|---|
| Active and in an allowed group (6.2) | Comes in, or comes back under the same pseudonym; names and groups as listed |
| Disabled, or in no allowed group any more | `suspended` |
| Not listed, and the IDM answers a question about this person with a clear no | `deprovisioned` |
| Not listed, but still there or without a clear answer; or listed without saying whether the account is active | Stays as it is; the comparison counts as `partial` |

- **With SCIM:** from somebody whom SCIM keeps, a listing only takes away, because an IDM can push that a person may not use the platform any more and still list them. Their groups come with the listing if the IDM does not push groups.
- **Nested groups:** SCIM from Entra ID provisions direct members only. The listing must therefore name the groups above a group as well (Keycloak does); K02 stores the effective membership.
- **Mapped groups** (allowed groups, group-to-area mapping, groups with a role, "standing orders enabled") are referenced by the IDM's immutable group object id, never by display name; a rename changes nothing. If a mapped group disappears at the IDM, its memberships are not removed silently: the comparison has the finding `mapped_group_missing`, K21 hears of it once (7.2), the health report names the group, and K02 keeps the last known state for 24 h, then removes it.
- **Not believed:** a listing without anybody, and one whose identifiers are not those of the sign-ins. Nothing changes then, and an administrator has to look at the connection. Nor does K02 start with a `listing` that has neither `allowed_groups` nor `scim` beside it, because that would take the platform from everybody.
- **Newer changes win:** whoever has changed since the IDM was asked stays as they are until the next comparison.
- **Evidence:** each correction is an entry `k02.person` with the source `reconcile` and an event, like every change of the directory (7.2). Each comparison is one entry `k02.reconcile` with the number of corrections, in the same run; of a series of failures only the first one has an entry. Every 100 corrections it waits until they are proven, so a sign-in never waits long behind it.
- **No answer:** nobody loses anything, because outages must not stop the platform. The next attempt follows after a minute. The health report says so from the first failure on, and K15 sees that there is a notice. An admin can switch the installation to "strict"; then no agent gets a token once the last comparison is more than 4 h ago.
- **Several instances** can run. The database has for each IDM when it is due, and whoever moves this time on makes the comparison. An instance that ends gives its comparison back; if one is killed, the next comparison follows an interval later.

### 6.4 Cut-off and revocation list

- Deprovisioning, suspension, erasure, agent suspension, delegation revocation and runtime kill set `revoked_before = now` on the affected identity or revoke the delegation.
- K02 publishes a **revocation list** (`GET /v1/revocations?since=`) and the event `k02.revocation`. Verifiers poll every 10 s or consume the event. While they have no current list they poll every 2 s, because then they take no token at all. Entries live as long as the longest token (5 min) plus skew, then drop out.
- **One clock:** cut-offs and the times in tokens come from the clock of K02's database, whichever instance writes them. A cut-off lies one second after the change, because tokens carry whole seconds.
- **No gap:** an answer is complete up to its `until`, which lies 30 s behind that clock, longer than a change may take. What was recorded later comes with it and again with the next answer.
- **How long it takes** until no component takes a token any more of somebody who was disabled at the IDM: with a push, the poll of the list (10 s). Without one, at most the interval (15 min), the pause of the reconciler (5 s), the comparison itself and the poll. The stand measures both in every acceptance run (`stand check revocations`). Measured on 31 Dec 2026 with an interval of 5 min: with a push, the first question afterwards was refused; without one, 4 min 4 s, and 4 min 52 s right after a comparison (at most 5 min 15 s). Somebody signed out gets no new token at once; the token they had went on for 4 min 56 s (part 4, 4).
- The K14 kill switch for an agent, an area or the installation ends all its runtimes at once (7.4).
- On K18 emergency rotation of `k02.access-token`, all tokens signed with the old key become invalid when a component reads the keys again: within a minute, or five while K02 or K18 is silent. Tokens by the new key count at once (K18 LLD 4.7).

---

## 11. Open points

| No. | Point | Proposal |
|---|---|---|
| L02-4 | SCIM library or own layer | Decided: own layer. K02 keeps few attributes of a person and ignores the rest, so a library for whole resources would bring more than it saves. No compliance suite runs in CI yet |
| L02-17 | Nobody can take the platform from a person at K02 itself. It learns of it from a push or with the next comparison, and a halt covers an agent or an area, not a person (K14 LLD 2). An IDM that does not push leaves up to the interval in between | The IDM stays the only place where a person is disabled. Whoever looks after the connection can ask K02 for a comparison at once. The other way round, somebody stays suspended whom a push has suspended and whose return the IDM never pushed (8), and nobody sees it: the comparison is to count the people who are listed as active but whom a push has suspended, and the health report is to say how many there are |
| L02-18 | How long a comparison itself may take. 6.4 counts it but names no number, so only the interval bounds it | The stand allows one second with some fifty people. A number for large directories needs a measurement with one |

---

## 12. Deviations

| Difference to the design | Why | Until |
|---|---|---|
| SCIM answers for people only; the operations for groups do not exist yet | One piece after the other | They are built |
| The reconciler reads SCIM only: not Microsoft Graph, not the Admin SDK of Google, and no manager | K02 cannot prove itself there yet ([part 4](lld-sign-in.md), 5) | Decided, and built with K18 |
| No "strict" mode, no comparison of "standing orders enabled" with the scope in Exchange | Both are about agents | Agents are built |
