---
title: Sign in
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: panel/app/api/auth/login/route.ts panel/lib/api/forward.ts panel/lib/auth/cookies.ts api/internal/handler/auth.go api/internal/service/auth.go api/internal/repository/sessions.go
lang: en
export: pdf
export_toc: true
---

# Sign in

> Starts when a staff member submits the sign-in form, and ends with a new session held in two httpOnly cookies, or with one answer that does not say why it failed.

## 1. Summary

| | |
|---|---|
| Trigger | the sign-in form on `/<locale>/login` |
| Started by | a staff member ([actors](../actors.md)) |
| Modules involved | [auth](../modules/auth.md), [authorization](../modules/authorization.md) (the privileged check) |
| Successful outcome | a new refresh token family; the `session_at` and `session_rt` cookies set; the browser holds the user, never a token |
| Typical duration | well under a second; most of it is one bcrypt comparison at cost 12 |

## 2. Diagram

```mermaid
flowchart TD
    subgraph Browser
        A["Sign-in form: email, password"]
        OK["Signed in: the page it came from"]
        BAD["Wrong email or password"]
        WAIT["Too many attempts: wait"]
        DOWN["The API cannot be reached"]
    end
    subgraph Panel["Panel POST /api/auth/login"]
        B{"Same-origin POST, body under 1 MB?"}
        R["403 or 413, the API is not called"]
        C["Forward with one fresh X-Forwarded-For"]
        K["Set session_at and session_rt, return the user"]
    end
    subgraph API["API POST /v1/auth/login (auth)"]
        D{"login_ip limit"}
        F{"login_email limit"}
        G{"Account found, active, has a password?"}
        H["Spend bcrypt time on a dummy hash"]
        I{"Password matches?"}
        P["Privileged? superuser or a privileged permission"]
        J{"Lock the user row: same hash, still active?"}
        L["Security event auth.login_failed"]
        M["Insert the family, sign the access token, auth.login_succeeded"]
    end
    A --> B
    B -- "no" --> R
    B -- "yes" --> C
    C -- "API unreachable" --> DOWN
    C --> D
    D -- "over" --> WAIT
    D -- "ok" --> F
    F -- "over" --> WAIT
    F -- "ok" --> G
    G -- "no" --> H --> L --> BAD
    G -- "yes" --> I
    I -- "no" --> L
    I -- "yes" --> P --> J
    J -- "changed meanwhile" --> BAD
    J -- "yes" --> M --> K --> OK
```

## 3. Steps

| # | Step | Module | Note |
|---|---|---|---|
| 1 | The form posts `{email, password}` to the panel's own route. | panel | `LoginForm.tsx` |
| 2 | The route refuses a request that is not same-origin, or a body over 1 MB. | panel | `forwardPost`, `sameOriginRequest`, `readCapped` |
| 3 | It calls the API with headers it builds itself and one `X-Forwarded-For` entry: the client address it read through its trusted hops. | panel | `callUpstream` |
| 4 | The router counts the request under `login_ip`, 10 a minute. | auth | `middleware.RateLimit` |
| 5 | The service normalises the address and counts it under `login_email`, 5 per 15 minutes, whether or not an account exists. | auth | `AuthService.Login` |
| 6 | An unknown, invited or disabled account spends the bcrypt time anyway and gets the same answer as a wrong password. | auth | `burn` |
| 7 | The password is compared; then the privileged check picks the absolute lifetime: 12 hours or 90 days. | auth, authorization | `AuthService.privileged` |
| 8 | In one transaction the user row is locked `FOR SHARE`, the hash and status checked again, the database clock read, and the new family's first token inserted. | auth | `Store.IssueSession` |
| 9 | The access token is signed with the database time as `iat`, to the microsecond. | auth | `AuthService.mint` |
| 10 | The panel sets both cookies, httpOnly and SameSite=Lax, `session_rt` only on `/api/auth/session`, and returns the user. | panel | `sessionCookies` |

## 4. Failure paths

| Where | What breaks | What the system does | What the user sees | Is work lost |
|---|---|---|---|---|
| 2 | Cross-site request or oversized body | 403 or 413 from the panel; the API is not called | an error message | no |
| 3 | The API cannot be reached, or does not answer in 15 s | 502 `NETWORK` | "the API cannot be reached" | no |
| 4, 5 | A limit is reached | 429 with `Retry-After`; security event `ratelimit.hit` | "too many attempts", with the wait | no |
| 5 | The limiter itself fails | a logged 500; nobody is let through | a generic error | no |
| 6, 7 | Unknown address, inactive account, wrong password | 401 `INVALID_CREDENTIALS`; `auth.login_failed` with the reason, never the password | "wrong email or password" | no |
| 7 | Permissions cannot be read | a logged 500; no session | a generic error | no |
| 8 | The password or status changed between step 7 and the lock | `ErrStale`, answered as invalid credentials; nothing inserted | "wrong email or password" | no |
| 8 | The database fails | the transaction rolls back; a logged 500 | a generic error | no |

## 5. Idempotency

| | |
|---|---|
| If it runs twice | Each successful submission starts its own family. Two sign-ins are two sessions; neither affects the other. |
| Guarded by | nothing is needed: a sign-in creates, it never updates. The user row lock orders it against a password change or a disable. |
| Enforced in | `api/internal/repository/sessions.go` `Store.IssueSession` |
| Test | `api/internal/service/auth_test.go` `TestLogin_PasswordChangedBetweenCheckAndLock` |

## 6. Invariants

| ID | Rule | Why it exists | Test |
|---|---|---|---|
| F-LOGIN-01 | The browser never receives a token: both live in httpOnly cookies set by the panel. | A script on the page, injected or not, can then never read one. | `panel/lib/auth/cookies.test.ts` "sets both cookies httpOnly, SameSite=Lax, on their own paths" |
| F-LOGIN-02 | Every failure the user can cause gets the same answer and the same bcrypt time. | The form must not tell anyone which addresses have accounts. | `TestLogin_EveryFailureLooksTheSame` |
| F-LOGIN-03 | The address the API rate limits is the one the panel resolved through its trusted hops; a browser-sent `X-Forwarded-For` is never read. | Otherwise one client defeats the per-IP limit by inventing addresses. | `panel/lib/http/clientip.test.ts` "counts hops from the right, so a browser-sent entry is never read"; `panel/lib/api/upstream.test.ts` "builds every header itself and sends the client address as one fresh entry" |

## 7. If this flow changes

| Affected | Why |
|---|---|
| [Session refresh](./refresh.md) | It starts from the family and the lifetime chosen here. |
| [Auth](../modules/auth.md) M-AUTH-01, M-AUTH-02, M-AUTH-05 | The sign-in invariants. |
| [Security rules](../rules/security.md) | Cookies, client address, rate limits. |

## Open

Rate limits are counted per API process ([open questions](../open-questions.md) Q-01).
