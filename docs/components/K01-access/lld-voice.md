# K01 Access: low-level design, part 3: phone agent

| | |
|---|---|
| **Status** | Draft |
| **Part 1, part 2** | [lld.md](lld.md), [lld-external.md](lld-external.md) (outward-facing agents, identity levels) |
| **Decisions** | [ADR-0029](../../decisions/ADR-0029.md) (phone agent), [ADR-0027](../../decisions/ADR-0027.md) (outward-facing agents), [ADR-0028](../../decisions/ADR-0028.md) (feature switches) |
| **Contracts** | [`k01-voice.asyncapi.yaml`](../../../contracts/k01-voice.asyncapi.yaml) (`k01.voice.v1`), [`k01-voice-lines.openapi.yaml`](../../../contracts/k01-voice-lines.openapi.yaml) (`k01.voice-lines.v1`); speech in [`k10-model.openapi.yaml`](../../../contracts/k10-model.openapi.yaml); evidence `k01.call` |

---

## 1. Principles

- The telephony provider carries the call; Mycelvion runs the agent. Mycelvion places no calls of its own (ADR-0029, 1).
- A call is one front conversation (part 2) on channel `voice`. Everything part 2 says about identity levels, untrusted input, the baseline and limits applies unchanged; this part adds only what a phone needs.
- The front agent works in text. Speech becomes text and text becomes speech in `k01-voice`, through K10.
- The fixed parts of a call (AI notice, consent, verification, hand-over, refusals) are **deterministic dialogues** of `k01-voice`. No model decides them, and the agent cannot skip or change them.
- Switchable features: `front.agents` and `front.voice` for calls, `front.call-recording` for keeping anything after the call, `front.contact-verification` for E1. Unknown state counts as off (K18 LLD part 2, 6).

## 2. Building blocks

```mermaid
flowchart LR
  C[Caller] --- P[Telephony provider<br/>numbers, PSTN, SIP]
  P -- provider webhooks and media stream --> A[Voice adapter<br/>one per provider family]
  A -- k01.voice.v1, WSS, mTLS --> V[Call controller<br/>k01-voice, Go]
  V --> K10[K10 transcribe, speak]
  V --> F[k01-front core<br/>conversation, levels, limits]
  F --> K06[K06 front session] & K09[K09 contact lookup] & K02[K02 external party]
  F --> K07[K07 hand-over hook]
  V --> R[(Recordings<br/>object store, K18 data keys)]
  V --> K13[K13 k01.call]
```

| Building block | Task | Technology |
|---|---|---|
| Voice adapter | Verifies the provider's webhook signatures, answers or refuses calls, relays audio and keypad tones, carries out transfers and hang-ups; stateless | Language of the provider's SDK where needed (Go by default); runs in the `k01-voice` pod with its own K22 certificate |
| Call controller | Call state, turn taking, deterministic dialogues, playback, recording, limits, evidence | Go |
| Voice activity detection | End of a caller turn, barge-in | In-process model (e.g. Silero VAD, MIT); no content leaves the pod |
| Recordings | Transcripts and audio kept with consent | Area object store, each file encrypted with a data key from K18 (`wrap`) |

`k01-voice` is its own deployment next to `k01-front`, on its own host name, reachable only from the provider's published address ranges and with the provider's signature or mTLS.

### 2.1 The unit

Nobody outside reaches the call controller itself: the adapters stand between it and the provider. So the unit has only an inner door, with two contracts.

| Contract | Who may call | With what |
|---|---|---|
| `k01.voice-lines.v1` | `k01` only, the unit for the organisation's people | Its certificate and the access token of the administrator (audience `k01`), which it passes on as it does to every other component |
| `k01.voice.v1` | The adapters `k01-voice-<family>` | Their certificate; the protocol has no place for a token |

The administration of lines is thus the only thing for which the unit takes the token of an employee, and it never comes from the side of the callers: `k01-front`, the adapters and every other component are refused (`k01.forbidden.edge`), whatever token they show. As in part 2, 2.1, no list that names `k01` means `k01-voice` or an adapter.

Whom the unit calls, with its own certificate and the purpose `customer-service`:

| Component | Operation | What for |
|---|---|---|
| K10 | `transcribe`, `speak` | Speech (8) |
| K06 | `stopSession` | End of the front session at a hand-over (6.4) |
| `k01-front` | no contract yet (L01-V4) | Conversation, turns, codes, hand-over (4, 6.3, 6.4) |
| K03 | `decide`, with the first line | `registry.manage` for a change to a line (3) |
| K18 | `getFeatureState`; keys | `front.agents`, `front.voice`, `front.call-recording`; recordings, caller hash |
| K13, K14 | as every unit | Evidence, halts |

The unit is built as a hull (ADR-0043): its operations, and the place where adapters open their connections, answer `k01.unavailable.not_built`.

## 3. Voice lines

A **voice line** binds phone numbers to one front agent. It is configured per line in `k01.voice-lines.v1` by an area administrator of "public front" and becomes active only after a second one confirms (four eyes, like the external agent allow-list, K04 LLD 3.3; K03 action `registry.manage` on the front agent's registry entry).

| Field | Content | Default |
|---|---|---|
| `numbers` | E.164 numbers the provider routes to the line | – |
| `front` | The front agent (its K02 handle) | – |
| `adapter` | Adapter family and the K18 secret reference for the provider's credentials | – |
| `languages` | Languages offered, first one the default; the caller may switch | `en` |
| `notice` | AI notice text per language (6.1) | product text |
| `recording` | `off`, `transcript`, `audio-and-transcript` (needs `front.call-recording`) | `off` |
| `retention_days` | Transcript (at most 90) and audio (at most 30) | 90, 30 |
| `code_by_speech` | Spoken one-time codes allowed (6.3) | `false` |
| `data_class` | Data class of the call for K10 routing (8); only `confidential` | `confidential` |
| `transfer_targets` | E.164 numbers or SIP URIs of the service team, each with service hours and a time zone | – |
| `fallback` | Number the provider forwards to when the line refuses a call (e.g. feature off) | none |
| `limits` | Overrides of 7 | – |

A change to `transfer_targets` or `fallback` is a K21 signal (transfer lists are the usual target of toll fraud).

## 4. Call flow

```mermaid
sequenceDiagram
  participant P as Provider and adapter
  participant V as k01-voice
  participant F as k01-front
  participant S as K06 front session
  P->>V: call.offered (dialled, caller number)
  V->>V: features, K14, limits
  V->>P: call.accept, play notice (no barge-in)
  V->>P: consent question (if recording)
  P->>V: audio of a caller turn
  V->>V: K10 transcribe
  V->>F: turn text
  F->>S: first turn: start session; later: message
  S-->>F: answer (disclose step)
  F-->>V: answer, flags
  V->>V: K10 speak
  V->>P: audio
```

1. **Offer.** The adapter sends `call.offered` with the dialled number (which selects the line) and the caller number unless withheld; `k01-voice` keeps the number in memory only and derives the caller hash (7). `k01-voice` checks `front.agents`, `front.voice`, K14 halts for the front agent and area, and the limits (7). If any check fails it sends `call.refuse`; the provider plays its fixed message or forwards to `fallback`. Evidence `k01.call` `refused` with the reason.
2. **Accept.** `k01-voice` creates the external party in K02 (level E0, channel `voice`) through `k01-front`, plays the notice (6.1) and, if the line records, asks for consent (6.2).
3. **Turns.** For each caller turn: K10 `transcribe`, then the text goes to `k01-front` as a message of the conversation. The first turn starts the front session in K06; later turns are messages to the same session (K06 LLD 2). The session starts with `untrusted_input` (part 2, 1).
4. **Answers.** The answer comes back through the `disclose` step as in part 2, 4. `k01-voice` speaks it with K10 `speak`, sentence by sentence as soon as each sentence is complete.
5. **Signals.** The session's `signals` (K06 contract) are read by K01 and never spoken: `verification_needed` starts the verification dialogue (6.3); `handover` starts the hand-over (6.4).
6. **End.** On hang-up, end of the maximum length or a final hand-over: the session ends, the conversation ends, the external party expires, turn texts in memory are dropped, and `k01.call` `ended` records duration, turns and outcome.

## 5. Turn taking and latency

- End of turn: voice activity detection, 700 ms of silence by default; keypad tones end a turn at once (`#` or 3 s after the last digit).
- **Barge-in:** when the caller speaks during an answer, playback stops (`playback.clear`), except during the AI notice and the consent question.
- **Targets** (p95, measured from end of turn to first audio): 1.5 s for an answer without crossing calls; 3 s otherwise. If no answer is ready after 2 s, `k01-voice` plays a fixed holding phrase ("One moment, please."), at most every 5 s.
- Silence: after 10 s `k01-voice` asks once whether the caller is still there; after a further 10 s it ends the call with a fixed goodbye.
- Words the caller may always say are handled by `k01-voice` before the agent sees the turn: "a person" (and its equivalents per language) or key 0 → hand-over; "stop recording" or key 9 → withdrawal (6.2); key `*` → repeat the last answer.

## 6. Deterministic dialogues

### 6.1 AI notice

The first audio of every call, from the line's `notice` per language, synthesised once and cached. Barge-in is off until it ends. It is played again after the caller returns from hold. The front agent's instructions require a truthful answer to "Am I talking to a machine?"; K08 tests for front agents include that case. Hard limit H-04 has no switch: a line without a notice cannot be saved.

### 6.2 Recording consent

Only when `front.call-recording` is on in the area and the line's `recording` is not `off`. After the notice: "May we keep a transcript [and a recording] of this call to handle your request? Say yes or press 1; say no or press 2." Only "yes" (per language, matched by `k01-voice`, not the agent) or key 1 counts; anything else, or 10 s of silence, is no. The answer is evidenced (`k01.call` `consent`, `granted` or `refused`).

| State | Audio | Turn texts |
|---|---|---|
| Feature off, line `off`, or no consent | Never stored | In memory for the call; dropped at call end |
| Consent, `transcript` | Never stored | Stored as the conversation transcript |
| Consent, `audio-and-transcript` | Both sides, from consent to withdrawal or end | Stored |

Withdrawal ("stop recording", key 9) stops storing at once; what was stored stays under retention and can be erased through K17. If the feature is switched off during a call, storing stops at once. The provider never records (adapter configuration, checked at line activation).

### 6.3 Verification (E1)

Starts when the session signals `verification_needed`, or when the caller asks for it. Needs `front.contact-verification`; without it the agent stays at E0 and offers a hand-over.

1. "Please say or key in your customer number." A spoken number is read back for confirmation; keyed digits end with `#`.
2. `k01-front` runs part 2, 3: contact lookup in K09 and the code by SMS or e-mail to the contact on file, sent by `k01-front` through a K20 translator (ADR-0030). The caller hears the same sentence whether or not the reference exists.
3. "Please key in the code." While a code is expected, keypad tones go to `k01-front` only; audio is not transcribed. With `code_by_speech`, the audio of that turn is transcribed and the digits go straight from the K10 result to the confirmation, never into the session or the turn texts.
4. On success the level is E1 (new fact version, part 2, 3) and the agent continues with the caller's original question. After 5 wrong codes the reference path is locked (part 2, 3) and the caller is offered a hand-over.

Where the operator offers `app` on the line (ADR-0031), step 2 may instead send a confirmation request to the operator's customer app; the caller hears the number to pick and the call continues at E1 when the app confirms it. Caller ID never raises the level, also when it equals the number on file.

### 6.4 Hand-over

Triggers: "a person" or key 0; the session signals `handover`; a failed or locked verification; `front.voice` or `front.agents` switched off; a K14 halt; a limit reached during the call.

1. `k01-voice` ends the front session (K06 stop) so that the agent does not continue.
2. **Hook to K07:** `k01-front` posts the event `k01.handover` (`k01.events.v1`) to the K07 hook intake (mTLS with its K22 certificate). It starts the front agent's hand-over workflow, which has only person tasks and acts for nobody (K07 LLD 3.2). Fields: conversation, channel, front, level, bound reference (if any), reason code, the agent's hand-over note (marked untrusted), callback consent and number, transcript reference (with consent only). The workflow's first step is a person task for the account's users. This is the same hook for every front channel (part 2, 4 step 6).
3. **Live transfer** if a transfer target is within its service hours: `k01-voice` tells the caller and sends `transfer` with that target; the adapter transfers the call (the task id travels as call data where the provider supports it, e.g. a SIP header). If the transfer fails or nobody answers within 60 s, the caller returns to `k01-voice` and gets the callback offer.
4. **Callback** otherwise: "Shall a person call you back on this number?" Yes adds the number to the task (callback consent); no leaves the task without a number and the caller hears how else to reach the company.

A hand-over is not an agent action, so the rule of two and the inbound order of the front session play no part (ADR-0029, 7). Evidence `k01.call` `handed_over` with reason and kind (`transfer`, `callback`, `task-only`).

## 7. Limits and abuse

| Limit | Default |
|---|---|
| Concurrent calls per line | 20 |
| Concurrent calls per caller hash | 1 |
| Calls per caller hash and day | 10 |
| Maximum call length | 15 min (one minute before: fixed warning) |
| Cost cap per call | K16, per line; speech from K10 and telephony minutes from the adapter's `call.ended` |
| Spoken input per turn | 60 s; longer turns are cut and the caller is asked to be brief |

A withheld number counts as one caller per line, with 5 concurrent calls and no daily cap. The caller hash is an HMAC of the E.164 number with a K18 key of the area (rotated yearly; no reversal). Calls over a limit get a fixed message and a callback offer, or are refused at offer time. K21 signals: call spikes per line or caller hash, repeated verification lockouts, cost cap reached, transfer list changed. K14 can halt one front agent, which ends its calls (6.4).

## 8. Speech through K10

`k01-voice` calls `POST /v1/transcriptions` per caller turn and `POST /v1/speech` per sentence. It calls with its K22 certificate and no token, purpose `customer-service`, run = the conversation's run, and header `Mycelvion-Requester` with the `x-` pseudonym for evidence. K10 accepts these task types only from the `k01-voice` SPIFFE ID and decides `model.use` for principal `Service::"k01-voice"` with the call's data class (K10 LLD 2.1). The data class of a call is `confidential`. No line can set `restricted`, because the purpose `customer-service` does not have it, so K03 would allow no model and the line could neither hear nor speak. Audio is never masked; only models cleared for that class are candidates.

## 9. Data protection

Purpose `customer-service`. Kept after a call: evidence (hashes, codes, durations; never audio or text), the K07 task, and with consent the transcript (90 days) and audio (30 days), shorter if configured; holder row in K17 LLD 2. The caller number is kept only as a hash, except in a callback task. The provider is a processor of the operator; its configuration must keep no recordings or transcripts (operator information in the feature catalogue).

## 10. Failure cases

| Failure | Behaviour |
|---|---|
| K10 speech unavailable | Fixed recorded message from the cache, hand-over (6.4) |
| K06 or the front session fails | Fixed message, hand-over |
| K13 unreachable | No new calls (I-03); running calls get the fixed message and a hand-over without a K01 answer |
| K07 hook intake unreachable | Retried for 15 min from a queue in `k01-front`; live transfer still happens |
| Adapter connection lost | The call is ended by the provider's fallback; `k01.call` `ended` with `lost` |
| Feature state unknown | Off: refuse new calls, hand over running ones |

## 11. Tests

Notice is the first audio and cannot be interrupted; no notice, no saved line; silence on the consent question stores nothing; withdrawal stops storing; with the feature off nothing is kept after a call; caller ID equal to the number on file stays E0; a keyed code never appears in K10 or session input; spoken code only with `code_by_speech`; "a person" and key 0 lead to a hand-over at any point, also after an E1 read; transfer only to listed targets, never to a number from the caller or the agent; halt and switch-off end the agent within 5 s of the event; limits per line and caller hash; latency targets under load (20 calls).

## 12. Open points

| No. | Point | Until |
|---|---|---|
| L01-V1 | First adapter families (EU-hosted CPaaS with bidirectional media streams; SIP through an open SIP-to-WebSocket gateway) | Start of stage 4 |
| L01-V2 | Audio formats: 8 kHz G.711 μ-law and 16 kHz linear PCM in the protocol; others in the adapter | With L01-V1 |
| L01-V3 | Latency targets confirmed with the chosen speech models | Stage 4 pilot |
| L01-V4 | No contract between `k01-voice` and the core in `k01-front`. Proposal: an internal contract with the consumer `k01-voice` and the operations start, turn, request and confirm a code, confirm by app, hand over, end | Before the first call |
