# K14 Kill switch: high-level design

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.3 (what K02 does on a halt; interfaces as built; who acts on a halt by itself) |
| **Build stage** | 1 |
| **Sources** | [HLD 0.3](../../01-high-level-design.md) K14, I-03; analysis 3 (Actarius: halting is not denying); [K13 LLD](../K13-evidence-chain/lld.md) 3.2, [K18 LLD](../K18-keys-package-operations/lld.md) |
| **LLD** | [lld.md](lld.md) |

## 1. Purpose

K14 stops things, fast and independently: an agent, a tool, an action type, a task, a single token, a key, an area or the whole installation. It keeps working when decision (K03) and proof (K13) do not, and every crossing halts if it cannot reach K14.

## 2. Responsibility

- Halt orders by scope, with reason and author; immediate effect at all crossings.
- **Fail-closed signal:** crossings poll or stream K14's state; without an answer for 30 s they halt.
- Watch K13's heartbeat (every 5 s) and publish "evidence chain missing" so crossings halt (I-03).
- **Installation halt** needs two people or a documented review; **release** starts an observation phase.
- Follow-ups: tell once what happened, so that K02 ends the runtimes of halted agents and K18 locks keys; have open action tokens revoked at K19.
- Own journal of halts and releases, forwarded to K13 when it is available.

## 3. Boundaries

- K14 does not decide permissions and does not judge content; it only stops.
- Halting is not denying: halted requests get `halted`, never `forbidden`.
- K14 never starts or allows anything; a release only removes its own halt.

## 4. Interfaces

| Direction | Interface | Contract |
|---|---|---|
| Provided | Halt, release, state (poll and stream) | `k14.halt.v1` (OpenAPI) |
| Provided | Events: halted, released, observation ended | `k14.events.v1` (AsyncAPI) |
| Used | Heartbeat of K13, anomalies of K15 | `k13.events.v1`, `k15.events.v1` |
| Used | Who may halt and release | `k03.decision.v1`; people come through K01 with a token of `k02.identity.v1` |
| Used | Signature of a release, health of K18 | `k18.key-service.v1` |
| Used | Revocation of action tokens (stage 2) | `k19.action-token.v1` |
| Used | Evidence (asynchronous), health of K13 | `k13.evidence.v1` |

K02 ends runtimes and K18 locks keys by themselves: K02 on the event `k14.halted`, K18 because it follows the state (LLD 3.6).

## 5. Key design decisions

| No. | Decision | Rationale |
|---|---|---|
| K14-D1 | **Own Go service with an embedded Raft cluster** (3 nodes, `hashicorp/raft`, MPL-2.0); no shared database | Independent of the platform's PostgreSQL and of K13 |
| K14-D2 | **Pull-based state with versions**; crossings keep the last state and halt after 30 s without a fresh one | Fail-closed without depending on message delivery |
| K14-D3 | **Halts never need a signature to be obeyed**; releases are signed (K18) and two-person for installation scope | A broken key service must not prevent stopping |
| K14-D4 | **Own journal**, forwarded to K13; entries that come late stand behind a `k14.journal.gap` | Proof follows, stopping comes first |

## 6. Risks

| Risk | Countermeasure |
|---|---|
| K14 itself fails | Raft majority; crossings halt without it (fail-closed), which is safe but stops service: alert at once |
| Misuse to cause outages | Roles per scope; installation halt only with two people; every halt evidenced |
| Lost release after recovery | State is replicated; release requires the observation phase anyway |
| Lost halts after the loss of all nodes | No node forms a new cluster by itself; after a loss K14 begins with a halt of the installation (LLD 3.8) |
