# K18 Keys, package and operations: low-level design, part 3: secrets

| | |
|---|---|
| **Version** | 1 Jan 2027, draft 0.8 (a value in the name or the reason is refused, 4.1; who changes a secret can say which version they have seen, 4.2; what an empty list says, 4.1; draft 0.7: K18 reads all epochs of the evidence chain, 4.3; draft 0.6: which destruction counts after the evidence chain has begun a new epoch, 4.3; draft 0.5: one library for the holders, 3; draft 0.4: which destruction counts for which version, 4.3; how long a value is readable without the key service, 5; draft 0.3: a unit of its own, 1.1; what is stored, and what a backup still has, 2; who is refused how, 3 and 4.1; what becomes of the versions, 4.2; the evidence chain decides what is destroyed, 4.3; draft 0.2: `k10-adapter` holds the credentials of the model providers, 1; first version: ADR-0038) |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-features.md](lld-features.md) · **Part 4** [lld-operations.md](lld-operations.md) |
| **Decisions** | [ADR-0038](../../decisions/ADR-0038.md), [ADR-0033](../../decisions/ADR-0033.md) (guardians hold none), [ADR-0020](../../decisions/ADR-0020.md) (I-22, I-23) |
| **Contracts** | [`k18-secrets.openapi.yaml`](../../../contracts/k18-secrets.openapi.yaml), event `k18.secret.changed` in [`k18-events.asyncapi.yaml`](../../../contracts/k18-events.asyncapi.yaml), evidence `k18.secret`, K03 action `secret.manage` |

---

## 1. Scope

A secret is a credential that a Mycelvion workload presents to a system outside the platform: an API key of a model provider (K10), a client secret or certificate key of a source (K09 connector workers), a tool credential of a K11 adapter, the SMS provider's key, the smarthost password and the operator app backend's credential of `k01-front`, a telephony provider's key of a voice adapter. Keys that Mycelvion itself signs or wraps with stay in the key service (part 1); component certificates come from K22; people's tokens are never secrets here.

| Holder (owner) | Secrets | Read when |
|---|---|---|
| `k10-adapter` | Provider credentials (K10 LLD 1.1, provider record `credential_ref`) | First use, `k18.secret.changed`, cache expiry |
| `k09-connector-<source>` | Source credentials per connector (K09 LLD 6) | Same |
| `k11-adapter-<protocol>` | Credentials of the tools it reaches, one per tool and named like it, where no user context applies (K11 LLD 4.1) | Same |
| `k01-front` | SMS provider, smarthost, operator app backend (K01 LLD part 2, ADR-0030, ADR-0031) | Same |
| `k01-voice-<family>` | Telephony provider per adapter family (K01 LLD part 3) | Same |

### 1.1 Unit

The unit `k18-secrets` answers `k18.secrets.v1`. It is not a part of the key service:

- The key service starts before K13 and K02 (I-23) and must work without K03. Secrets need all of them: nobody reads without proof, and nobody changes anything without a decision of K03.
- Neither of the two has both parts. The key service never sees a credential, and this unit has only sealed ones, for each of which it needs the key service.

It is written in Go like the feature switches (part 2), because it consists of the same parts: K03, K13, the event transport, PostgreSQL and sealed texts. There are libraries for all of them.

## 2. Storage

- **Sealed in the database of the unit** (`wrapped` in the metadata). Each version is encrypted with AES-256-GCM under a data key that the key service has wrapped with `k18.secret` (part 1, 3). The additional data is `<owner>/<name>/<version>`, so a value that somebody moves to another secret in the database cannot be opened there. What people write as reasons is sealed in the same way and bound to its hash, which the evidence chain has as well.
- A row per version says who has created and destroyed it, when, and which entry of the evidence chain proves its creation. These rows stay for the life of the installation, because evidence refers to them. Only the sealed value is erased.
- **What a backup still has:** a value that was erased here is in the older backups of the database until these expire, sealed. Its key cannot be destroyed for one value alone. Destroying a version therefore ends its use in Mycelvion, but only the system outside can make the credential worthless. After a leak both have to happen, and K01 says so when somebody destroys a version.
- **Secret store** (`secret_store`): ADR-0038 also allows OpenBao KV v2, Azure Key Vault secrets or an HSM vendor's store, in which K18 would keep each version under `mycelvion/<owner>/<name>/<version>`. No such adapter is built.
- Values never appear in Helm values, configuration maps, logs, traces, events or evidence. The readiness check (part 1, 5.5) fails when a Helm value or configuration map of a Mycelvion workload matches a credential pattern.

## 3. Reading

1. The holder calls `readSecretValue` with its K22 certificate, purpose `system.secret-read` and a run ID. An access token is not looked at here and proves nothing.
2. K18 takes the owner from the certificate's workload name. Owner and path must match exactly; otherwise it answers `404`, the same as for an unknown secret, and evidences `refused` with `not_owner`. It does not look for the secret before.
3. A version that does not exist, is destroyed or whose overlap is over is `404` as well. Without a version, the current one is meant.
4. K18 opens the value, writes `k18.secret` with `read` to K13, and only then returns it with `Cache-Control: no-store` and `cache_max_s` (default 3600, for a version in overlap never longer than it is readable). Without K13 it halts (`503`, I-03). An entry can stand for a read whose answer got lost on its way.
5. The holder keeps the value in memory only, never on disk, and reads again after `cache_max_s`, on `k18.secret.changed` for its own subject, or when the external system refuses the credential (at most once per minute). Without an answer of K18 it asks again after two seconds. In Go it is the library [`libs/go-secrets`](../../../libs/go-secrets/README.md) for all holders.

During a halt of the installation, or of the holder, nobody gets a value: no component that holds a credential works then (K14 LLD 3.9).

## 4. Administration

The view is part of the K01 administration surface, like feature switches. An administrator sees metadata only: kind, versions, who has created them and why, expiry, last read. A value is never returned to a person.

### 4.1 Who may do it

The first check that fails gives the answer:

| Check | Refusal | Evidence |
|---|---|---|
| For `putSecretVersion`: the value is neither in the name nor in the reason | `k18.invalid.request`, with `name` or `reason` as detail | none |
| Somebody acts for themself: the token names a person and no agent | `k18.forbidden.denied` | `refused` with `agent` |
| K03 allows `secret.manage` on `Secret::"<owner>/<name>"`: people in the IDM group mapped to `secret-admins` (rule `default.secret.admins-manage`), agents never (`baseline.admin.no-agent`) | `k18.forbidden.denied` | the entry of K03 |
| For `putSecretVersion` and `destroySecretVersions`: a sign-in at most 5 minutes old | `k18.forbidden.sign_in_age` | `refused` with `sign_in_age` |

**A value in the wrong field** would stay for good. A name is in the metadata, in the events and in the evidence chain, and a credential of 32 hexadecimal digits is also a name that fits. Everybody who manages secrets reads the reasons, and the chain has their hash. So this is the first check of all, because the question to K03 and every refusal after it put the name into the chain. Case, spaces and line breaks make no difference. A very short value can be in a reason by chance; the person words it differently then. It can also match the name, such as the password `models` for the secret `models`; then it takes another name or another value. Two things K18 cannot see: a part of a value, and a credential in the name or the reason when something else is in the field for the value. It does not look at the reason of a destruction, because the request has no value to compare with.

No error of this unit repeats what was in a field. The detail has the name of the field, also when a time stamp cannot be read, and the log has the same text.

`listSecrets` returns the secrets that K03 allows. When there are none of these, K18 asks K03 one more question: whether the person may manage the secrets of that owner at all (`Secret::"<owner>/*"`). If so, the list is empty; if not, the answer is the refusal of K03. Without an owner the question is about `Secret::"k18-secrets/*"`. This unit holds no secret, so a rule allows that only to somebody who may manage secrets whoever holds them. Somebody who may manage those of one component alone names it, or gets a refusal as long as it has none. The question is the same whether there are secrets or not. So nobody learns from the answer which systems are connected, unless they may manage them. A person who acts through an agent is refused there as well; the entry is `system.refused`, because the request names no secret.

### 4.2 Versions

| What happens | To the versions | Evidence | Event |
|---|---|---|---|
| A value without a current one before it | The new one is `current` | `created` | `created` |
| A value instead of the current one | The new one is `current`; the one before is `overlap` until `readable_until`: 24 h by default, at most 7 days, `0` ends it at once. An older overlap keeps its own end | `rotated` | `rotated`, with the end of the overlap |
| The overlap is over | `destroyed`, within a minute; nobody gets the value from the end of the overlap on | `overlap_ended` | none, `rotated` has named the time |
| Somebody destroys versions, for example after a leak | `destroyed` at once | `destroyed` per version | `destroyed` per version |

- No older version becomes current when the current one is destroyed. Holders get `404` until somebody stores a new one, so that a leaked credential is never followed by an older one that nobody has thought of.
- **Two people who change the same secret:** in `based_on` somebody says which version was current when they looked, `0` when none was. If it is another one by now, or none, K18 answers `k18.conflict.changed_meanwhile` and stores nothing, and the evidence chain has no entry. K18 compares while it holds the lock of the secret, so only one of two requests at the same time succeeds. It is the current version and not the newest one that counts, because a destruction makes no new version: a page from before a leak would otherwise store the credential again that somebody has just destroyed. After a lost answer the same request does not store the value a second time either.
- **Without `based_on` the last one wins,** and nobody is told: the value of the one before goes into the overlap like any other. Whoever shows a secret to a person before they change it knows the version and sends it.
- A destruction waits for the reads of the same secret that have begun before it. After its answer nobody gets the value any more.
- A credential whose expiry is in the past is refused, and one whose owner is no workload that the contract lets read secrets: nobody could ever use it.
- `putSecretVersion` and `destroySecretVersions` need a reason of at least 20 characters.
- What an answer needs is read before anything changes. An error therefore means that nothing has changed, unless the database fails at the very end (4.3).

### 4.3 The chain and the database

Every change has its entry in the evidence chain before it is stored (I-03). The database can fail in between, or lose what it had in a restore. K18 therefore compares the two after its start and once a minute (`UPKEEP_INTERVAL`), one hour back before the newest entry that it knows and over all epochs of the chain:

- **Destroyed is what the chain calls destroyed.** A version for which it has `destroyed` or `overlap_ended` loses its value here too. Such an entry counts only for a version that was created before it, because after a restore a version number can come a second time. The order of the entries in the chain says what was before. Their numbers do not, because they begin again when the chain goes on in a new epoch after a loss (K13 LLD 6.1). So K18 knows the creation of a version by the hash of its entry; when the reading does not meet it, it counts as before the destruction. In rare cases that is wrong, and a value in force is destroyed that has the number of an older one. Either a restore has set the numbers back, somebody has stored a new value, and then the chain has lost the entry about it, while it still has the one about the destruction of the older value. Or the clock of K13 was set back, and the creation has a time before the hour that is read. Somebody has to store the value again then, and nothing is disclosed. The other way round a value could stay readable that was destroyed. A version that is stored while K18 reads the chain waits for the next comparison. So a restore brings no destroyed credential back into use, and a destruction whose answer was an error is completed, also when the chain has lost other entries since.
- **Which value there is, only the database can say.** An entry `created` or `rotated` whose version was never stored, or got lost in a restore, changes nothing. No version names such an entry as its proof, and the next value can get the same number.

Until the first comparison has succeeded, the unit is not ready and answers `k18.halted.provider`.

The same round ends the overlaps that are over, and looks for credentials that expire within 14 days or have expired: they are a notice in the health report, which K15 turns into an alert (K15 LLD 3).

## 5. Failure cases

| Case | Behaviour |
|---|---|
| K13 unavailable | No read, no change (I-03): `k18.halted.evidence` |
| Key service unavailable, or its key halted | No read, no change: `k18.halted.keys`. The unit keeps a data key that it has used for at most five minutes (part 1, 4.1), so what is sealed with it is readable for that long |
| Database unavailable | `k18.unavailable.provider`; the unit is not ready |
| K03 unavailable | No administration: `k18.halted.provider`. Holders go on reading |
| Event transport unavailable | The change is in effect and its event waits. The holder learns of it after `cache_max_s`, or when the system outside refuses the old credential |
| K18 does not give a value, for whatever reason | Holders keep what they have in memory until `cache_max_s`, then halt the calls that need it |
| Value expired (`expires`) | Still returned; the notice of 4.3 says so 14 days before; the holder reports the refusal of the system outside |
| Certificate revoked (K22) | mTLS fails; no read |

## 6. Tests

- Owner reads its secret; a certificate of another workload gets `404` and a `refused` entry, whether the secret exists or not.
- An agent's token and a service account are refused on every operation for people; an old sign-in on every change; values never appear in responses to people, in the log, the evidence or the events.
- A value that is also in the name or the reason is refused before K03 is asked, and the evidence chain has no entry. No error has anything of the request.
- Somebody who has seen another current version than there is stores nothing: not when it was replaced, and not when it was destroyed. Without `based_on` the value is stored.
- Whoever may manage no secret gets the same refusal for a list whether there are secrets or not, with an owner and without. An administrator gets an empty list.
- Rotation: the holder receives `k18.secret.changed`, reads the new version, and the old one is unreadable after the overlap.
- What the chain calls destroyed is not readable after a restore, whether the entry is in the current epoch of the chain or in an earlier one. A new value with the same version number stays.
- Without K13, the key service or K03 nothing is read or changed that needs them.
- Readiness check fails on a credential in a Helm value.
- Stage 0 key custody report (ADR-0032, E0-8) lists the store per installation (`secret_store` or `wrapped`).
