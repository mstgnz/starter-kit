---
title: Session refresh
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: panel/lib/api/browser.ts panel/app/api/proxy panel/app/api/auth/session/refresh/route.ts panel/lib/auth/refresh.ts panel/lib/api/server.ts api/internal/service/auth.go api/internal/repository/sessions.go
lang: en
export: pdf
export_toc: true
---

# Session refresh

> Starts when the panel needs a new access token, and ends with the next pair of the same family in the cookies, or with the session ended.

## 1. Summary

| | |
|---|---|
| Trigger | a call through `/api/proxy` got 401; a proxy answer said the token ends within 60 s; a page loaded with no access cookie |
| Started by | the panel, on behalf of a signed-in staff member |
| Modules involved | [auth](../modules/auth.md), [authorization](../modules/authorization.md) (only through the lifetime chosen at sign-in) |
| Successful outcome | the presented refresh token is marked used; the next token of its family and a new access token are in the cookies; the family's absolute expiry is unchanged |
| Typical duration | tens of milliseconds; no bcrypt |

## 2. Diagram

```mermaid
flowchart TD
    subgraph Browser
        A1["A call through /api/proxy got 401"]
        A2["The answer carried x-session-refresh: soon"]
        A3["Page load with no access cookie"]
        RT["Each waiting call retried once"]
        SO["Sent to sign-in"]
        ERR["Error shown, still signed in"]
    end
    subgraph Panel["Panel /api/auth/session/refresh"]
        B["One refresh per page, shared by every waiting call"]
        C{"Refresh cookie present?"}
        SF["One API call per token in this process"]
        K["New cookies set"]
        G["GET: 303 back to the page"]
        GL["GET: 303 to sign-in, with a reason when it was 429 or 5xx"]
    end
    subgraph API["API POST /v1/auth/refresh (auth)"]
        D{"refresh_ip limit"}
        E{"Shape valid and token known?"}
        F["Lock the user FOR SHARE, claim the token in one conditional UPDATE"]
        H{"Claimed?"}
        RV["Family revoked: auth.refresh_revoked_family"]
        GR["Used under 30 s ago: refuse, revoke nothing"]
        RU["Used earlier: revoke the family, auth.refresh_reuse"]
        EX["Expired: auth.refresh_expired"]
        J{"Account still active?"}
        IN["Revoke the family: auth.refresh_inactive_user"]
        L{"refresh_family limit"}
        RB["Roll the claim back: 429"]
        M["Insert the next token of the family, sign the access token"]
    end
    A1 --> B
    A2 --> B
    B --> C
    A3 --> C
    C -- "no" --> SO
    C -- "yes" --> SF
    SF -- "API unreachable" --> ERR
    SF --> D
    D -- "over" --> ERR
    D -- "ok" --> E
    E -- "no" --> SO
    E -- "yes" --> F --> H
    H -- "no: revoked" --> RV --> SO
    H -- "no: reused in grace" --> GR --> SO
    H -- "no: reused late" --> RU --> SO
    H -- "no: expired" --> EX --> SO
    H -- "yes" --> J
    J -- "no" --> IN --> SO
    J -- "yes" --> L
    L -- "over" --> RB --> ERR
    L -- "ok" --> M --> K
    K --> RT
    K --> G
    SO -.-> GL
    ERR -.-> GL
```

The dotted edges are the page-load path (`GET ?redirect=`): there the browser lands on the
sign-in page in both cases, with a reason on the address when the cause was a limit or an
outage.

## 3. Steps

| # | Step | Module | Note |
|---|---|---|---|
| 1 | A call through `/api/proxy` meets a 401 (or the cookie is gone), or its answer carries `x-session-refresh: soon`, or a Server Component finds no access cookie and redirects to `GET /api/auth/session/refresh?redirect=<page>`. | panel | `browser.ts` `call`; `server.ts` `serverGet` |
| 2 | In the browser, one refresh runs per page; every call that met a 401 waits for it. | panel | `createBrowserApi` `refresh` |
| 3 | The refresh route reads `session_rt`, which the browser sends only to `/api/auth/session`. | panel | `REFRESH_COOKIE_PATH` |
| 4 | Concurrent requests with the same token in one panel process share one API call. | panel | `panel/lib/auth/refresh.ts` `singleFlight` |
| 5 | The router counts the request under `refresh_ip`, 30 a minute. | auth | `middleware.RateLimit` |
| 6 | The service checks the token's shape, then in one transaction locks the account `FOR SHARE`, reads the database clock and claims the token: `used_at` set only if it is unused, unrevoked and unexpired. | auth | `Store.RotateSession` |
| 7 | Not claimed: the reason decides what happens (§4). Claimed for an inactive account: the family is revoked. | auth | `AuthService.Refresh` |
| 8 | The family is counted under `refresh_family`, 10 a minute. Over it, the transaction rolls back, so the claim is undone and the token still works later. | auth | `TestRefresh_FamilyLimitKeepsTheTokenUsable` |
| 9 | The next token keeps the family and its absolute expiry; its idle expiry is 30 days, never past the absolute one. The access token is signed with the database time. | auth | `AuthService.mint` |
| 10 | The panel sets both cookies. The browser retries each waiting call once; the page-load path answers 303 back to the page. | panel | `sessionCookies` |

## 4. Failure paths

| Where | What breaks | What the system does | What the user sees | Is work lost |
|---|---|---|---|---|
| 3 | No refresh cookie | 401 without an API call; GET: 303 to sign-in | the sign-in page | an unsent form is lost |
| 4 | The API cannot be reached | 502 `NETWORK`; the cookies stay | an error, still signed in; on page load, the sign-in page saying the API cannot be reached | no |
| 5, 8 | A limit is reached | 429 with `Retry-After`; `ratelimit.hit`. At step 8 the claim is rolled back. | an error, still signed in; on page load, the sign-in page with `RATE_LIMITED` | no |
| 6 | Unknown or malformed token | 401 `INVALID_REFRESH` | the sign-in page | no |
| 7 | The family was revoked (sign-out, password change, disable, role change, reuse) | 401; `auth.refresh_revoked_family` | the sign-in page | no |
| 7 | The token was rotated under 30 s ago: a second tab, a retry, or another panel instance | 401; nothing revoked; the winner holds the new pair | that tab goes to the sign-in page, though the session is intact: the winner's cookies are the browser's cookies, so the next page load works | no |
| 7 | The token was rotated more than 30 s ago | the whole family revoked; `auth.refresh_reuse` | every tab of that session goes to sign-in | no |
| 7 | Idle or absolute expiry passed | 401; `auth.refresh_expired` | the sign-in page | no |
| 7 | The account was disabled behind the token | the family revoked; `auth.refresh_inactive_user` | the sign-in page, where sign-in fails | no |
| 10 | The retried call gets 401 again | the browser ends the session once | the sign-in page | the call is not retried again |

A refused refresh never clears the cookies: a concurrent request may have just set fresh
ones, and a dead refresh token does no harm.

## 5. Idempotency

| | |
|---|---|
| If it runs twice | With the same token at the same moment: exactly one call gets the next pair; the others get 401 and revoke nothing. Later, inside 30 s: refused, nothing revoked. After 30 s: the family is revoked. |
| Guarded by | the conditional `UPDATE` claim under the account's row lock, in the database; the panel's single flight only saves API calls |
| Enforced in | `api/internal/repository/sessions.go` `Store.RotateSession`; `panel/lib/auth/refresh.ts` `singleFlight` |
| Test | `TestRotateSession_ConcurrentCallsHaveOneWinner`, `TestFlow_ConcurrentRefreshesGetOnePair`; `panel/lib/auth/refresh.test.ts` "gives concurrent callers with one token one rotation and the same result" |

## 6. Invariants

| ID | Rule | Why it exists | Test |
|---|---|---|---|
| F-REFRESH-01 | A refresh never extends the family's absolute expiry. | A stolen token must not keep a session alive by being used. | `TestRefresh_NeverPastTheAbsoluteExpiry` |
| F-REFRESH-02 | A refresh that fails for any reason other than an API refusal is an error, never a sign-out. | A network blip must not throw a staff member out of a half-filled form. | `panel/lib/api/browser.test.ts` "does not sign out when the refresh fails for another reason" |
| F-REFRESH-03 | Concurrent 401s on one page cause one refresh, and each call is retried once. | N calls must not burn N rotations and trip reuse detection against themselves. | `panel/lib/api/browser.test.ts` "shares one refresh among concurrent 401s and retries each request once" |
| F-REFRESH-04 | A family limit hit leaves the token usable. | A burst of refreshes is not a reason to end a session. | `TestRefresh_FamilyLimitKeepsTheTokenUsable` |

## 7. If this flow changes

| Affected | Why |
|---|---|
| [Sign in](./login.md) | Sets the family and its absolute expiry. |
| [Sign out](./logout.md) | Revokes the family this flow rotates. |
| [Auth](../modules/auth.md) M-AUTH-03, M-AUTH-04, M-AUTH-05, M-AUTH-08 | The rotation invariants. |
| [Users](../modules/users.md) M-USERS-04 | Disable and role change end what this flow keeps alive. |

## Open

Rate limits are counted per API process ([open questions](../open-questions.md) Q-01).
