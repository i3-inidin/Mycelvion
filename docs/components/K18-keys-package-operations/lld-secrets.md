# K18 Keys, package and operations: low-level design, part 3: secrets

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.2 (`k10-adapter` holds the credentials of the model providers, 1; first version: ADR-0038) |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-features.md](lld-features.md) |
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

## 2. Storage

- **Secret store configured** (OpenBao KV v2, Azure Key Vault secrets, an HSM vendor's store): K18.S writes each version there under `mycelvion/<owner>/<name>/<version>` and keeps only metadata. Store `secret_store`.
- **No secret store:** K18.S encrypts each version with AES-256-GCM under a data key wrapped by `k18.secret` (key catalogue, part 1, 3), additional data `<owner>/<name>/<version>`, in its SQL store. Store `wrapped`.
- Values never appear in Helm values, configuration maps, logs, traces, events or evidence. The readiness check (part 1, 5.5) fails when a Helm value or configuration map of a Mycelvion workload matches a credential pattern.

## 3. Reading

1. The holder calls `readSecretValue` with its K22 certificate, purpose `system.secret-read` and a run ID. No access token is accepted on this path.
2. K18.S takes the owner from the certificate's workload name. Owner and path must match exactly; otherwise it answers `404` (the same as for an unknown secret) and evidences `refused` with `not_owner`.
3. K18.S writes `k18.secret` with `read` to K13, then returns the value with `Cache-Control: no-store` and `cache_max_s` (default 3600). Without K13 it halts (`503`, I-03).
4. The holder keeps the value in memory only, never on disk, and reads again after `cache_max_s`, on `k18.secret.changed` for its own subject, or when the external system refuses the credential (at most once per minute).

## 4. Administration

- People in the IDM group mapped to `secret-admins` manage secrets (K03 `secret.manage` on `Secret::"<owner>/<name>"`, rule `default.secret.admins-manage`); agents never (`baseline.admin.no-agent`). The view is part of the K01 administration surface, like feature switches.
- `putSecretVersion` needs a sign-in at most 5 minutes old and a reason. The new version becomes current; the previous one is `overlap` until `readable_until` (default 24 h, at most 7 days), then destroyed (`overlap_ended`). K18 publishes `k18.secret.changed`.
- `destroySecretVersions` destroys at once, for a leaked credential; holders whose version is gone get `404` and read the current one.
- An administrator sees metadata only: kind, versions, creation, expiry, last read. A value is never returned to a person.

## 5. Failure cases

| Case | Behaviour |
|---|---|
| Secret store unavailable | Reads and writes answer `503` (`halted`); holders keep cached values until `cache_max_s`, then halt the calls that need them |
| K13 unavailable | No read, no change (I-03) |
| Value expired (`expires`) | Still returned; K15 alerts 14 days before and at expiry; the holder reports the external refusal |
| Certificate revoked (K22) | mTLS fails; no read |

## 6. Tests

- Owner reads its secret; a certificate of another workload gets `404` and a `refused` entry.
- A person's token on the read path is refused; an agent's token on the admin path is refused; values never appear in responses to people.
- Rotation: the holder receives `k18.secret.changed`, reads the new version, and the old one is unreadable after the overlap.
- Readiness check fails on a credential in a Helm value.
- Stage 0 key custody report (ADR-0032, E0-8) lists the store per installation (`secret_store` or `wrapped`).
