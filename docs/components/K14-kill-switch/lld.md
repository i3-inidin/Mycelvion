# K14 Kill switch: low-level design

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.3 (events of the state stream; K03, K07 and K18 follow the state) |
| **HLD** | [hld.md](hld.md) |
| **Contracts** | [`k14-halt.openapi.yaml`](../../../contracts/k14-halt.openapi.yaml), [`k14-events.asyncapi.yaml`](../../../contracts/k14-events.asyncapi.yaml); evidence types `k14.halt`, `k14.release` in [`k13-event-types.operations.yaml`](../../../contracts/k13-event-types.operations.yaml) |

---

## 1. Building blocks

| Building block | Task | Technology |
|---|---|---|
| Halt service | API, Raft state machine, state versions | Go, 3 nodes, `hashicorp/raft` with BoltDB log on local volumes |
| Watchers | K13 heartbeat, K18 health; turn missing signals into system halts | Inside the halt service (leader only) |
| Executor | Follow-up actions: revoke at K02 and K19, lock keys at K18 | Inside the halt service, idempotent, retried |
| Journal forwarder | Sends journal entries to K13; marks gaps | Inside the halt service |
| Client library | For crossings: poll or stream, cache, fail-closed timer, match a request against halts | Go and Rust |

---

## 2. Halt model

| Field | Content |
|---|---|
| id | UUIDv7 |
| scope | `installation`, `area`, `agent`, `tool`, `action_type`, `task`, `token`, `key`, `system` |
| target | Area id, agent pseudonym, tool id, action type, run id, token id, key ref; empty for installation |
| reason | Code (`incident`, `misuse`, `test`, `evidence_missing`, `keys_unavailable`, `report`, `other`) and short text |
| author | Pseudonym(s); for `system`, the watcher |
| effect | `stop` (all calls) or `read_only` (crossing 1 and 2 continue, crossing 3 halts) |
| state | `active`, `observation`, `released` |
| times | created, released, observation until |

A front agent (ADR-0027) is halted with scope `agent`; the whole external entry with scope `area` on the "public front" area. A halt ends running calls of the front agent: `k01-voice` plays a fixed message and hands the caller to a person; hand-over runs in K07 are not halted with the agent (ADR-0029). A request is halted if any active halt matches it: installation; its area; its agent (`act`); the tool or action type it uses; its run; its token; the key it needs. Matching is done in the client library from the state snapshot, so crossings do not call K14 per request.

---

## 3. Flows

### 3.1 State distribution

- `GET /v1/state` returns all active halts and a monotonically increasing version (ETag); `GET /v1/state/stream` sends the same as Server-Sent Events: an event `state` at the start and on every change, and an event `keepalive` with the current version every 5 s. A node that has lost the majority ends its streams, so a keep-alive always means that the state is current.
- Crossings (K01, K05, K09, K10, K11, K19, K20) and the components that check halts themselves (K03, K06, K07, K18) use the stream, falling back to polling every 2 s. If no fresh state (stream event, keep-alive or poll) arrives for **30 s**, the client library reports `halted` for every request (fail-closed).

### 3.2 Halt

1. An authorised person (role per scope, checked by K03 `halt.order` if K03 answers; if K03 is unavailable, a locally cached role list is used, because stopping must not depend on K03), a rule of K21 (stage 2) or a watcher orders a halt.
2. Raft commits it; the state version increases; the stream pushes it. Target: effective at all crossings within 2 s.
3. The executor performs follow-up actions: agent → K02 revokes runtimes (cut-off); token → K19 marks it invalid; key → K18 locks; installation → K02 and K19 revoke all open tokens.
4. The journal entry is forwarded to K13 (`k14.halt`).

### 3.3 Installation halt

Requires either two people with the role `halt.installation` (second confirmation within 10 minutes) or one person plus a documented review reference. A system halt (`evidence_missing`, `keys_unavailable`) needs neither and is released automatically when the signal returns (after the observation phase).

### 3.4 Release and observation

1. A release names the halt and a justification; installation halts need two people; the release is signed via K18 (`k14.release` key). If K18 is unavailable, installation releases wait.
2. The halt moves to `observation` for a configurable time (default 15 min; installation 60 min): effect becomes `read_only` and K15 watches error and rejection rates; any new halt or anomaly returns it to `active`.
3. Then `released`; event `k14.observation.ended`.

### 3.5 Watchers

| Signal | Rule |
|---|---|
| K13 heartbeat | Missing for 30 s → system halt `evidence_missing`, effect `stop` |
| K18 health | Unavailable for 60 s → system halt `keys_unavailable`, scope installation, effect `read_only` (reads that need no new keys continue) |

---

## 4. Operations and failure cases

| Item | Value |
|---|---|
| Nodes | 3 (Raft), spread over zones where available; small profile: 3 pods on one or two VMs |
| Latency | Halt effective p99 ≤ 2 s |
| Loss of majority | No new orders possible; crossings halt after 30 s (fail-closed); alert |
| K13 down | Halts work; journal queued and forwarded later, gap marked |
| K03 down | Cached roles for halting; releases need K03 |

---

## 5. Tests

Fail-closed timing (crossings halt after 30 s without state), all scopes matched correctly, installation halt two-person rule, observation return on anomaly, Raft leader loss during a halt, K13 heartbeat loss → system halt → release after return, follow-up actions idempotent.

---

## 6. Open points

| No. | Point | Proposal |
|---|---|---|
| L14-1 | Physical emergency button (hardware) for on-premises sites | Optional, via a signed API client on a dedicated device |
| L14-2 | `read_only` effect for crossing 2 in an installation halt | Default continue; configurable |
