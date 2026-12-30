# K02 Identity: low-level design, part 3: service accounts for organisational agents

| | |
|---|---|
| **Version** | 16 Dec 2026, draft 0.2 (crossings without K20, ADR-0033) |
| **Part 1** | [lld.md](lld.md) · **Part 2** [lld-task-plans.md](lld-task-plans.md) · **Part 5** [lld-agents.md](lld-agents.md) |
| **Decisions** | [ADR-0025](../../decisions/ADR-0025.md) (service accounts), [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0023](../../decisions/ADR-0023.md) (disclosure about the requester) |
| **Contracts** | `ServiceAccount*` in [`k02-identity.agents.schemas.yaml`](../../../contracts/k02-identity.agents.schemas.yaml), `/v1/service-accounts` in [`k02-identity.accounts.yaml`](../../../contracts/k02-identity.accounts.yaml), claim `ins` in [`k02-access-token.schema.yaml`](../../../contracts/k02-access-token.schema.yaml), entity `ServiceAccount` in [`k03-policy.cedarschema`](../../../contracts/k03-policy.cedarschema); evidence `k02.service-account` |

---

## 1. What a service account is

An organisational agent (the HR desk, the IT helpdesk agent, the facility agent, a customer-facing front agent) does work for a function, not for one employee. It must not stop when one person goes on leave, and it must not borrow one person's rights.

A **service account** is a non-person principal of one area that holds the function's rights as K03 area policies. It belongs to an **owner** (the accountable department or team lead) with a **deputy**. A **user list** (IDM groups and persons, like a restricted distribution list) says who may use and instruct its agent.

The account holds rights, never credentials. System credentials (Graph application permissions, the HR system's API key) stay in the crossings K09, K10 and K11 (I-22, ADR-0033). The agent gets single-use step tokens under the account, with the instructing person in the token (`ins`).

## 2. Data

| Table | Main fields | Notes |
|---|---|---|
| `service_account` | pseudonym (`sa-` + 26 characters), name, area, owner, deputy, purpose, rights_ref (area policy set version), review_interval (≤ 180 days), review_due, state `requested / active / suspended / retired / rejected`, approved_by[2] | Owner and deputy are active persons of the area, never the same person |
| `service_account_user` | account, kind `group / person`, ref (IDM group object id or pseudonym) | K02 keeps the effective members as a K02-managed group `sa-<id>-users`, given to K03 as `ServiceAccount.users` (part 1, 3.5) |
| `agent_definition.service_account` | pseudonym | An organisational agent is bound to exactly one account; it never receives person delegations |

## 3. Lifecycle

1. **Request.** The owner requests the account in K01 or through `POST /v1/service-accounts`: name, area, deputy, purpose, user list, and the area policy set version that would grant its rights (drafted with the area's policy administrators, K03 LLD 5.2).
2. **Approval.** Two different area administrators approve (`/approvals`); neither may be owner or deputy. The rights policy set needs its own four-eyes activation in K03. Only then is the account `active`.
3. **Binding.** The owner binds organisational agent definitions to the account (field `service_account`); K04 admits them with the manifest flag `organisational: true` and risk class at least `limited`.
4. **Changes.** Owner or deputy changes the user list directly (evidenced, effective within 60 s). Owner, deputy and rights changes need a new approval by two area administrators.
5. **Review.** At `review_due` the owner confirms account, users and rights with a fresh sign-in; otherwise the account is `suspended` and its agents stop.
6. **Owner or deputy leaves.** As for agents ([part 5](lld-agents.md), 1): while one of the two is active the account works; area administrators reassign with four eyes. If both are gone, the account is suspended at once (no grace period: it holds function rights).
7. **Retire.** Owner or an area administrator retires the account; bound agents stop, open plans close, standing orders end.

## 4. Running under the account

| Mandate | Who instructs | Check |
|---|---|---|
| `user_request` | A person on the user list, in K01 or Teams | K01 sends the person's token; K02 checks membership and sets `ins` = that person |
| `agent_request` | Another agent's request reaches the organisational agent's inbox | Accepted only from requesters on the user list (or the account's inbound order); `ins` = the requester's person |
| `standing_order` | Owner or deputy signs with their order key | `ins` = signer; the order ends when the signer stops being owner or deputy |
| `workflow_step` | The run's person | Must be on the user list |

- The **delegation** for an organisational agent is created by the owner at binding time (mode `standing`, scopes within the account's rights). It is the account's delegation, not the owner's: it never carries the owner's own rights.
- **Tokens:** `sub` = the account, `act` = the agent runtime, `ins` = the instructing person, plus `del`, `aut`, `stp` (access token schema). Checks 1 to 10 of [part 5](lld-agents.md), 3 apply with the account in place of the delegator; check 6 also requires the instructing person to be active and on the user list at the time of each exchange.
- **K03** sees the account as principal and the instructing person as `context.instructed_by`. Baseline: an account acts only through its agent and only when `instructed_by` is an active member of its users (`baseline.service-account.*`).
- **Disclosure.** The account usually sees more than the person who asks. Its agent answers people only through `disclose:<kind>/requester` scopes (ADR-0023) or data of class `public`/`internal`; K01 withholds items about anyone else.
- **Approvals** (K11 referrals) are never decided by an account or its agent (I-06); eligible approvers are people.

## 5. Evidence

`k02.service-account` records request, approval, rejection, user list change, owner or deputy change, review, suspension and retirement, with the account, the acting person and the policy set version. Every step token carries `ins`, so every crossing's evidence names the instructing person.

## 6. Tests

User on the list allowed, user not on the list refused, user removed from the list refused within 60 s, account without its agent refused, disclosure of another person's record withheld, owner approving own account refused, both owner and deputy gone suspends the account, standing order signed by a non-owner refused.
