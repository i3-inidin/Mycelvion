# K01 Access: low-level design, part 4: outer edge and sessions

| | |
|---|---|
| **Version** | 30 Dec 2026, draft 0.1 |
| **Part 1** | [lld.md](lld.md), above all 2 (channels), 5 (limits) and 7 (security) |
| **Decisions** | [ADR-0018](../../decisions/ADR-0018.md) (post-quantum), [ADR-0020](../../decisions/ADR-0020.md) (trust model), [ADR-0038](../../decisions/ADR-0038.md) (caller authentication), [ADR-0042](../../decisions/ADR-0042.md) (errors) |
| **Contracts** | [`k01-web.openapi.yaml`](../../../contracts/k01-web.openapi.yaml), [`k01-api.openapi.yaml`](../../../contracts/k01-api.openapi.yaml), [`k01-errors.yaml`](../../../contracts/k01-errors.yaml); K02's side in [K02 LLD part 4](../K02-identity/lld-sign-in.md) |

People reach only K01. Whoever calls from outside has no certificate of the installation, and what goes back is read by somebody the platform may not know. This part says who may call, how a session begins and ends, and what leaves the installation.

---

## 1. Who calls, and how they prove it

| Caller | Proof | What they reach |
|---|---|---|
| The web application in a browser | Cookie of its session (section 3). A request that changes something also has the value `csrf` of the session in the header `Mycelvion-CSRF` | `k01.web.v1`, `k01.api.v1` |
| A person's own program | Access token from K02 with a proof of its key in the header `DPoP` (RFC 9449) | `k01.api.v1` |
| A person's MCP client | The same | `/mcp` (part 1, 2.3) |
| An agent of the platform with a `disclose` step (ADR-0022) | Certificate and step token, as in every call between components | `requestAgent` and `getAgentRequest`, inside the installation only |

External customers and callers never come this way; they have their own entries with their own addresses (parts [2](lld-external.md) and [3](lld-voice.md)).

- **One audience.** The tokens of all channels are made out to `k01`: K02 knows only components as audiences. What a program may do follows from its scope and from the rights of the person, not from the channel for which it got its token.
- **People only.** K01 refuses a token with an agent in its actor chain. Agents ask K05 themselves, with a step token of their plan (K02 LLD part 2, 4.1). For AI applications that people use as MCP clients, part 1, 2.3 says what they may do.
- **K01 makes the context.** Every call from outside gets its purpose, run and trace here. What the caller sends for them is not read: the purpose is part of every decision about rights, and the run is how the evidence chain finds everything that belongs to a call. Each answer names its run in the header `Mycelvion-Run`.

## 2. Signing in

```mermaid
sequenceDiagram
  participant B as Browser
  participant K01 as K01
  participant K02 as K02
  B->>K01: GET /sign-in
  K01->>K02: pushAuthorization (state, nonce, PKCE, key)
  K01-->>B: cookie of the attempt, redirect to K02
  B->>K02: sign-in at the customer's IDM (K02 LLD part 4, 3)
  K02-->>B: redirect to /signed-in with code, state, iss
  B->>K01: GET /signed-in
  K01->>K02: token (code, PKCE verifier, proof of the key)
  K02-->>K01: access token for K01, id_token
  K01->>K13: k01.session started
  K01-->>B: cookie of the session, redirect to the application
```

1. **The attempt.** K01 makes `state`, `nonce`, the PKCE verifier and the key that will redeem the code, and keeps them for ten minutes, sealed with `k01.data`. The cookie `__Host-k01-sign-in` (`HttpOnly`, `Secure`, `SameSite=Lax`) says which attempt belongs to this browser; the database has only the hash of its value.
2. **One run.** The run that K01 names in `pushAuthorization` covers everything until the session has begun.
3. **The way back.** The attempt goes with its first use. Its `state` must be the one that comes back, and `iss` the address of K02 (RFC 9207). So nobody can let another person finish a sign-in that they have begun themselves, and a second click does nothing.
4. **The code.** K01 redeems it and checks the id_token: signature with K02's keys, issuer, its own `client_id` as the audience, and the `nonce` of the attempt.
5. **The session.** K01 keeps the session, writes `k01.session` (`started`), and only then sends the cookie. If an entry cannot be written, nobody ever learns the value of the cookie, so there is no session.

**The key belongs to the attempt,** not to an instance of K01, because the browser may come back to another instance. The tokens of the session are bound to the key of the instance that asks for them. This key is only in its memory: K02 takes an id_token from every instance of the unit (K02 LLD part 4, 4).

| Error from K02 | What the person sees |
|---|---|
| `access_denied` | Page `forbidden.denied`. The reason is in K02's evidence entry |
| `login_required` | K01 begins again with a fresh sign-in (`prompt=login`). If K02 says the same after that, the page `forbidden.denied` |
| `temporarily_unavailable`, `server_error` | Page `unavailable.provider` |
| A state that belongs to no attempt of this browser | Page `invalid.sign_in`; K01 does not ask K02 at all |

## 3. Sessions

**The cookie** `__Host-k01-session` has 256 random bits, `HttpOnly`, `Secure` and `SameSite=Strict`. No script can read it, no other site can send it. It ends with the browser.

**The pages are the same for everybody.** After a sign-in the browser comes from another site, so it sends no `Strict` cookie with its first request. The application is therefore a set of files without content, and asks for its session itself (`getSession`).

**What K01 stores:**

| Value | Form | For |
|---|---|---|
| Value of the cookie | SHA-256 | Finding the session |
| id_token | Sealed with `k01.data` | Every further token |
| Pseudonym, areas, chosen area, time of the sign-in, id of K02's session | As they are | `getSession`, evidence, signing out |
| Begin, last use, end | As they are | The end of the session |

There is no name, no address and no description of the browser, and no access token.

**Tokens.** With the id_token an instance gets an access token for K01 itself in the chosen area, and exchanges it for the component it is about to call. Both stay in memory. A token for a component never lives longer than the one it comes from, so K01 gets a new one for itself when less than half of its life is left. When K02 gives none any more, the session is over. When K02 cannot be asked, the session stays and the call fails with `halted.provider` or `unavailable.provider`; what K01 already has works until it runs out.

**Several areas.** Somebody with several areas works in one of them at a time (I-15); `chooseArea` changes it. Without a choice it is the first one in alphabetical order, as in K02.

**Requests from other pages.** A request that changes something needs the header `Mycelvion-CSRF` with the value `csrf` from `getSession`. K01 derives it from the value of the cookie (HKDF-SHA-256), so it needs no place in the store, and nobody can work out one from the other. In addition K01 refuses such a request when the browser itself says that it comes from another origin (`Sec-Fetch-Site`, `Origin`). Both are `forbidden.foreign_page`.

**End.** A session ends with the first of these:

| When | How |
|---|---|
| The person signs out | The session is gone when the answer comes. K01 tells K02 at once and, if K02 does not answer, again until it does or its session has run out by itself |
| 30 min without a request | K01 looks at the last use, K02 at the last token; the earlier one counts |
| 8 h after its begin | However much it is used |
| K02 gives no token any more | The person was suspended, has left or was cut off (K02 LLD part 4, 4) |

K01 writes `k01.session` with `ended` for the first, with `expired` for the others.

## 4. What leaves the installation

**Errors** are problems (RFC 9457) with only `type`, `title`, `status`, `code`, `class` and `retryable`. K01 removes origin, hops and the reference to the evidence entry (ADR-0042). Only an error of the class `invalid` says in `detail` which field does not fit, because the caller has to correct it. Every denial has the code `k01.forbidden.denied`, whatever its reason is. The two exceptions tell nothing about rights: `forbidden.signed_out` and `forbidden.foreign_page`.

**The reference for support** is the run in the header `Mycelvion-Run`. An administrator finds the whole chain with it.

**Pages.** For the two paths that a browser opens by itself, an error is a page in German or English with the text for the person and the reference.

**Headers** of every answer: `Content-Security-Policy` with `default-src 'self'`, without inline scripts and with `frame-ancestors 'none'`; `Strict-Transport-Security`; `X-Content-Type-Options: nosniff`; `Referrer-Policy: no-referrer`; `Cross-Origin-Opener-Policy` and `Cross-Origin-Resource-Policy: same-origin`.

**Not signed in** is the status 401. It has the header `WWW-Authenticate` with the address of the protected resource metadata (RFC 9728), so that a program finds K02 by itself.
