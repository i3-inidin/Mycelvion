# K18 Keys, package and operations: low-level design, part 2: feature switches

| | |
|---|---|
| **Version** | 31 Dec 2026, draft 0.8 (K18 reads all epochs of the evidence chain, and an activation that is over stays without effect, 4.5, 6; draft 0.7: an entry is known by its hash, also in a new epoch, 4.5; draft 0.6: the second person in the history, 3; who enforces what corrected, 2.1; one state version and sealed reasons, 3; the area of the token, 4.1; answers and codes of a refusal, how the second person finds the activation, 4.3; reading by components, 4.4; order of a change and comparison with the evidence chain, 4.5; E1 verification method features, ADR-0031; voice and call recording effects, ADR-0029; admin surface in K01; installation and readiness item R-15) |
| **Part 1** | [lld.md](lld.md) |
| **Decisions** | [ADR-0028](../../decisions/ADR-0028.md) (operator feature switches), [ADR-0026](../../decisions/ADR-0026.md), [ADR-0027](../../decisions/ADR-0027.md) |
| **Contracts** | [`k18-features.openapi.yaml`](../../../contracts/k18-features.openapi.yaml), [`k18-feature-catalogue.yaml`](../../../contracts/k18-feature-catalogue.yaml), errors in [`k18-errors.yaml`](../../../contracts/k18-errors.yaml), event `k18.feature` in [`k18-events.asyncapi.yaml`](../../../contracts/k18-events.asyncapi.yaml), evidence `k18.feature` |

---

## 1. Principles

- Mycelvion ships the full feature list. Features whose use may be legally restricted, depending on country, jurisdiction or time, are **switchable features**. The **operator** (the organisation that runs the installation, normally the customer) decides whether to use them (ADR-0028).
- **Off is easy, on is deliberate.** Deactivating takes one step. Activating and reactivating take a deliberate step that cannot happen by accident (4).
- **Fail closed.** A component that cannot learn the state treats a switchable feature as off.
- **Hard limits have no switch.** The catalogue lists them so that operators see the difference (2.2).
- K18 does not judge the law. The legal points in the catalogue are information for the operator, not legal advice and not a gate.

## 2. Catalogue

### 2.1 Switchable features

The catalogue [`k18-feature-catalogue.yaml`](../../../contracts/k18-feature-catalogue.yaml) is part of the package, signed with the release like the key rules (part 1, 5.1). An installation cannot add, remove or change entries. Each entry has: `id`, `title`, build `stage`, `default` (always `off` for the initial entries), `enforced_by` (components), `effect_when_off`, `legal_points` and `sources`.

| Feature | Enforced by | Effect when off |
|---|---|---|
| `people.availability-agents` | K04, K06 | No admission of `people_related` agents; their sessions do not start and end at the next step |
| `people.manager-absence-read` | K03 | Rule `default.team.absence-read` is dropped |
| `front.agents` | K01, K06 | External entry answers 503 "not offered"; no front sessions |
| `front.contact-verification` | K01, K09, K20 | No E1 codes; K20 blocks code messages; `lookupContact` refused unless `front.verify-magic-link` is on |
| `front.verify-magic-link` | K01, K09, K20 | No magic links; K20 blocks code messages with a link (ADR-0031); `lookupContact` refused unless `front.contact-verification` is on |
| `front.verify-passkey` | K01, K09 | No passkey sign-in or enrolment; bindings kept but not accepted; `lookupCredentials` refused unless `front.verify-agent-key` is on |
| `front.verify-app` | K01 | No confirmation requests to the operator's app backend |
| `front.verify-agent-key` | K01, K09 | No agent-key challenge or enrolment; `lookupCredentials` refused unless `front.verify-passkey` is on |
| `front.consumer-booking` | K01, K11 | No bookings by front agents; hand-over to a person |
| `front.voice` (stage 4) | K01 | Calls refused; running calls handed over to a person |
| `front.call-recording` (stage 4) | K01 | Nothing kept after a call; speech recognised in memory for the live call only; no consent question |

A new release may add entries, always in the off state (ADR-0028 point 5). Removing an entry or turning it into a hard limit needs an ADR; the update then sets the state to off before it removes the entry.

### 2.2 Hard limits

`hard_limits` in the catalogue lists what is never switchable: EU AI Act Art. 5 practices such as emotion inference at work (H-01), solely automated decisions with significant effect (H-02), health data beyond "absent" (H-03), the AI notice (H-04), the product boundary against ranking or assessing people (H-05) and the platform invariants (H-06). The admin surface shows them read-only next to the switches.

## 3. Data model

| Object | Fields | Note |
|---|---|---|
| **Switch change** | `feature`, `area`, `state` (on, off), `version` (the state version it made), `changed`, `changed_by` (pseudonym; for on, who has prepared it), `confirmed_by` (the second person, if one was needed), `reason`, `jurisdictions` (ISO 3166-1 alpha-2 list), `warning_hash` (for on), `evidence` | The newest change of a feature in an area is its state; without one it is off, so a new area starts with every feature off. Changes are never altered and are kept for the life of the installation: they are the history |
| **State version** | One number for the installation, together with the version of the catalogue it belongs to | Every change takes the next number and has it in its evidence entry and its event. A reader that knows a higher one ignores an answer with a lower one |
| **Challenge** | `id`, `feature`, `areas`, `warning` (text and hash), `phrase`, `prepared_by` (pseudonym), `expires` (prepare + 10 minutes, or first confirmation + 24 hours), `second_person_required`, `refusals`, `state` (open, waiting_second, confirmed, refused) | Single use; never reused after confirm, expiry or refusal. Kept, so that the hash of a warning in the evidence chain leads to the text that was shown |
| **Position** | Version and features of the newest catalogue taken over, and the time of the newest entry of the evidence chain that K18 has looked at | A comparison goes back one hour before that time (4.5) |
| **Installation setting** | `activation_second_person` (default false) | Changing it is itself a switch change with the same deliberate step |

Stored in K18.O's PostgreSQL database (CloudNativePG), backed up per part 1, 6.2. Reasons and warnings are texts by people; they are sealed with `k18.data` and never leave K18 except to the administrators of the feature. K13 holds their hashes. After a restore, K18 brings its state up to the evidence chain and republishes it before K14 lifts the halt (4.5).

## 4. Switching

### 4.1 Who

Only people in the group `feature-admins` of the area (K03 action `feature.manage` on `Feature::"<feature>@<area>"`, rule `default.feature.admins-manage`). Agents never switch features (`baseline.admin.no-agent`, and K18 itself refuses a token that names one). The operator names the members in its IDM.

The token of a person is for one area, and K03 refuses everything outside it (`baseline.area.resource`, I-15). So people see and switch the features of the area they work in at the moment, and a call that names another area is refused. The list of areas in the contract stays for the day this rule allows more.

### 4.2 Deactivation

`POST /v1/features/{feature}/deactivation` with the areas and a reason (20 to 2,000 characters). It needs no challenge and takes effect at once: K18 writes the state, the evidence entry `k18.feature` (change `deactivated`) and the event `k18.feature`. Components drop the feature at once on the event and at the latest after their cache time (60 seconds). Running sessions that use the feature end at their next step; nothing is undone in target systems. An area where the feature was switched off before stays as it is, so a repeated call changes nothing. To stop a feature faster or without a reason, K14 halts remain available.

### 4.3 Activation and reactivation

Two calls, by the same person, within 10 minutes:

1. **Prepare** `POST /v1/features/{feature}/activation` with the areas. K18 checks K03 (`feature.manage`) and a sign-in at the IDM at most 5 minutes old (`auth_time` of the access token). It returns a challenge: the warning (title, legal points, effect, the operator's responsibility; on reactivation also the date and reason of the last deactivation), its hash, the confirmation phrase `activate <feature> in <n> areas` and the expiry. Evidence: change `prepared`.
2. **Confirm** `POST /v1/features/{feature}/activation/{challenge}` with: the phrase typed by hand, the warning hash, a reason (20 to 2,000 characters), the jurisdictions considered, and `operator_responsibility: true`. K18 checks K03 again and refuses what the table below lists; evidence: change `refused` with the reason code. Three refusals end the challenge.
3. **Second person** (only if `activation_second_person` is true): another member of `feature-admins`, never the preparer, confirms with `POST /v1/features/{feature}/activation/{challenge}/second` after their own fresh sign-in and the same warning hash, within 24 hours. They find the activation with its warning, reason and jurisdictions at the feature (`waiting` in `GET /v1/features/{feature}`). Evidence: change `second_person_waiting` after step 2.
4. K18 writes the state `on`, the evidence (change `activated`) and the event.

| Refused because | Answer | Reason code in the evidence |
|---|---|---|
| The sign-in is older than 5 minutes (also in step 1) | 403 `k18.forbidden.sign_in_age` | `sign_in_age` |
| The phrase or the warning hash is another one | 422 `k18.invalid.confirmation` | `phrase`, `warning_hash` |
| Step 2 comes from somebody else than the preparer, or step 3 from the preparer | 422 `k18.invalid.confirmation` | `person` |
| The challenge has expired, was used or was refused three times | 409 `k18.conflict.challenge_ended` | `expired` |

A request without the reason, the jurisdictions or the statement of responsibility does not match the contract. It is refused before any of these checks (400) and counts as no attempt, so nobody writes the reason code `statement`.

**Admin surface (K01 web frontend, administration view "Features", K01 LLD 2.1):** the warning is a full page, not a dialog; the phrase field is never prefilled and does not accept paste; the confirm button stays disabled until all fields are filled. These are user interface rules; the server checks in step 2 do not rely on them.

### 4.3a After installation

A new installation starts with every switchable feature off. The installation guide (step 11) and the readiness item R-15 make the operator map the IDM group for `feature-admins` and review the feature list per area once; the check passes when the review is recorded, whether features stay off or not. **Which agents are people-related:** an agent is `people_related` when it computes or shows information about people other than the requester (availability, absences, planning). An agent that only answers a person about that person's own records (e.g. an HR desk disclosing remaining leave to the requester, ADR-0023) is not.

### 4.4 Reading

`GET /v1/features` returns the features the person may switch, with their state in the area of the token, and the hard limits; `GET /v1/features/{feature}` adds the history and the activations that wait for a second person. Both need `feature.manage`.

Components read `GET /v1/features/state?component=<id>` over mTLS (K22 certificate), get only the entries they enforce, and subscribe to `k18.feature`. `<id>` must be the component of the certificate. The state is also answered during a halt: a halt switches nothing off, and after its end no feature may be missing because its state got too old meanwhile.

Every component does the same with it; in Go it is the library [`libs/go-features`](../../../libs/go-features/README.md):

- It asks every 20 seconds, every 2 seconds while it has no answer, and at once after an event that names a newer state version than it knows.
- An answer counts for 60 seconds from the moment of the question, because it may lack what changed afterwards. Then every feature is off until the next answer.
- What an event `deactivated` names is off at once. An event `activated` alone switches nothing on; the answer of K18 does.
- An answer with a lower state version than one that K18 has named before is no answer.
- A component that asks for a feature that is not in the catalogue of its release, or that it does not enforce, does not start.

### 4.5 Order of a change, and the evidence chain as the authority

K18 makes one change at a time. In one transaction it takes the lock on the state version, compares itself with the evidence chain, writes the entry `k18.feature` with the next state version, waits for the confirmation of K13, and stores the change together with its event. Without the confirmation nothing is stored (I-03).

The outcome of a write can stay unknown: K13 may have taken the entry although its answer got lost, or K18 may stop before it has stored the change. **The entry decides.** K18 compares itself with the chain at its start, every minute and before every change, takes over each entry `activated`, `deactivated` or `added` that it has not stored, in the order of the chain, and publishes it like its own change. So a change whose entry exists takes effect within a minute, and the same comparison brings back what a restore has lost. An entry can arrive so late that another change has taken its state version meanwhile; it takes effect with the next number then, because components ignore a number they know already. K18 knows an entry by its hash and never by its number, because numbers begin again when the chain goes on in a new epoch after a loss (K13 LLD 6.1). It reads all epochs, so a change that the chain has kept takes effect also when the chain has lost other entries before the next comparison. What was stored before the loss stays in effect, and changes go on. What comes from the chain has no person and no reason in K18; the chain has the person as the principal of the entry and the hash of the reason.

**An activation that is over switches nothing on.** An entry can come to light after changes that stand behind it in the chain are already stored. It would get the highest state version, so an old `activated` would switch a feature on that somebody has switched off since. K18 therefore stores such an activation without the areas in which a stored change of the same feature comes later; if no area is left, nobody is told. The order of the chain says so, and also the state version: each entry names the next one at its time, so a stored change with this version or a higher one is later, even when the chain has lost its entry. When two late entries come to light in different comparisons, an earlier change can have such a version too; then the feature stays off, which is the safe side, and somebody has to switch it on again. The history of these areas does not show it; its entry stands in the chain. A `deactivated` that comes to light late does take effect: a feature that is off by mistake can be switched on again.

At its start K18 also compares the catalogue of the release with the features it knows: it adds new ones (`added`) and switches off, with evidence, what the release no longer has. A release with an older catalogue than the stored one changes nothing, so that going back to it destroys no decision. Until the first comparison has succeeded, components get a halt instead of a state, and the features are off (6).

## 5. Enforcement

| Component | Check |
|---|---|
| K01 | Before accepting a front channel, a verification or a voice call; 503 "not offered" for a feature that is off; `k01-voice` refuses calls (`call.refuse`) and hands over running ones (K01 LLD part 3) |
| K03 | Compiles the policy set without rules whose `@feature` is off in that area; recompiles on `k18.feature`; the policy version changes with the switch version |
| K04 | Admission of a `people_related` manifest |
| K06 | Session start and every step of agents bound to an off feature |
| K09 | `lookupContact` and `redeemContact`; `lookupCredentials` |
| K11 | Booking action types for front sessions |
| K20 | Code messages (`front.contact-verification`) and links in them (`front.verify-magic-link`) |

A feature that is off is reported to callers as "not offered", never as a legal reason. Every refusal by an owning component is evidenced in its usual entry with reason `feature_off`.

## 6. Failure cases

| Failure | Behaviour |
|---|---|
| K18 feature state unreachable | Components keep their cache for 60 seconds, then treat switchable features as off |
| K13 unreachable | No switch change (I-03); the call returns 503 |
| K13 or the database answers too late | The call returns 503. The change counts as not made until the next comparison finds its entry (4.5); the person reads the state before repeating |
| K03 unreachable, or a halt of the installation | Nobody can switch; components still read the state |
| Release without a feature that is on | K18 switches it off with evidence before it forgets the feature |
| Update adds a feature | Added off in every area; event `k18.feature` with change `added` |
| Restore to an older backup | The newest state from K13 wins: K18 replays `k18.feature` entries after the backup before reopening (4.5). It reads all epochs of the chain |

## 7. Tests

Deactivation takes effect in every enforcing component within 60 seconds; activation with a missing or wrong phrase or warning hash fails; old sign-in refused; challenge of another person refused; expired challenge refused; second person equal to the preparer refused; agent token refused; unreachable state means off; restore replays switches; a feature can be switched off after the chain has begun a new epoch, and a change from before it takes effect; an activation that comes to light after the feature was switched off switches nothing on, also when the chain has lost the entry of the switch-off; a change whose confirmation got lost takes effect; an older release changes nothing; every change has exactly one `k18.feature` entry; hard limits have no endpoint that changes them.

## 8. Deviations

Where the code (`services/k18-features`) knowingly differs from this design.

| Design | Code | Why |
|---|---|---|
| `activation_second_person` is changed by a switch change with the same deliberate step (3) | It is a setting of the unit (`ACTIVATION_PEOPLE`) | No operation, no evidence field and no right of K03 exists for something that belongs to the whole installation: `feature.manage` always names an area |
