---
title: Sign out
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: panel/app/api/auth/session/logout/route.ts panel/lib/auth/cookies.ts api/internal/handler/auth.go api/internal/service/auth.go api/internal/repository/sessions.go
lang: en
export: pdf
export_toc: true
---

# Sign out

> Starts when a staff member presses sign out, and ends with the session's family revoked at the API and both cookies cleared.

## 1. Summary

| | |
|---|---|
| Trigger | the sign-out button in the panel's navigation |
| Started by | a staff member ([actors](../actors.md)) |
| Modules involved | [auth](../modules/auth.md) |
| Successful outcome | every live token of the family has `revoked_at` set; `session_at` and `session_rt` are cleared; the browser is on the sign-in page |
| Typical duration | tens of milliseconds |

## 2. Diagram

```mermaid
flowchart TD
    subgraph Browser
        A["Sign out button"]
        Z["Sign-in page"]
    end
    subgraph Panel["Panel POST /api/auth/session/logout"]
        B{"Same-origin POST?"}
        R["403, nothing cleared"]
        C{"Refresh cookie present?"}
        D["Send the refresh token to the API"]
        K["Clear both cookies"]
    end
    subgraph API["API POST /v1/auth/logout (auth)"]
        E{"logout_ip limit"}
        F{"Shape valid and token known?"}
        G["Lock the account FOR UPDATE, revoke every live token of the family"]
        OK["200, the same answer either way"]
    end
    A --> B
    B -- "no" --> R --> Z
    B -- "yes" --> C
    C -- "no" --> K
    C -- "yes" --> D
    D -- "API unreachable: 502" --> K
    D --> E
    E -- "over: 429" --> K
    E -- "ok" --> F
    F -- "no" --> OK
    F -- "yes" --> G --> OK
    OK --> K --> Z
```

## 3. Steps

| # | Step | Module | Note |
|---|---|---|---|
| 1 | The button posts to the panel's logout route. | panel | `SignOutButton.tsx` |
| 2 | The route refuses a request that is not same-origin. | panel | `sameOriginRequest` |
| 3 | With a refresh cookie, it sends `{refresh_token}` to the API. | panel | the cookie reaches only `/api/auth/session` |
| 4 | The router counts the request under `logout_ip`, 30 a minute. | auth | `middleware.RateLimit` |
| 5 | A malformed or unknown token changes nothing and gets the same 200. | auth | `AuthService.Logout` |
| 6 | A known token's family is revoked under the account's `FOR UPDATE` lock, which waits for a rotation in flight and then sees the token it inserted. | auth | `Store.RevokeFamilyByToken`, `revokeFamily` |
| 7 | The panel clears both cookies, on the paths they were set on, whatever the API answered. The button then opens the sign-in page. | panel | `clearedCookies` |

## 4. Failure paths

| Where | What breaks | What the system does | What the user sees | Is work lost |
|---|---|---|---|---|
| 2 | Cross-site request | 403; nothing cleared or revoked | not reachable from the panel's own button; a forged sign-out from another site does nothing | no |
| 3 | No refresh cookie | 200; the cookies cleared | the sign-in page | no |
| 3 | The API cannot be reached | 502; the cookies cleared anyway. The family stays live at the API until it expires; the browser no longer holds its token. | the sign-in page; the button does not say the server-side end failed | no |
| 4 | The limit is reached | 429 relayed; the cookies cleared; the family stays live until it expires | the sign-in page | no |
| 6 | The database fails | a logged 500 relayed; the cookies cleared | the sign-in page | no |

## 5. Idempotency

| | |
|---|---|
| If it runs twice | The second run finds no cookie and answers 200. At the API, revoking a revoked family changes nothing: the update touches only rows with `revoked_at IS NULL`. |
| Guarded by | the `revoked_at IS NULL` condition and the account row lock |
| Enforced in | `api/internal/repository/sessions.go` `revokeFamily` |
| Test | `api/internal/router/flows_integration_test.go` `TestFlow_LogoutEndsTheFamily` (signs out twice) |

## 6. Invariants

| ID | Rule | Why it exists | Test |
|---|---|---|---|
| F-LOGOUT-01 | Sign-out revokes the family at the API; clearing the cookies alone is not sign-out. | A refresh token copied before sign-out must stop working. | `TestFlow_LogoutEndsTheFamily` |
| F-LOGOUT-02 | Every token gets the same answer, known or not. | Sign-out must not tell anyone which tokens exist. | `TestLogout_RevokesTheFamilyAndIgnoresUnknownTokens` |
| F-LOGOUT-03 | A sign-out during a refresh in flight also ends the token that refresh inserts. | Otherwise one live token survives the sign-out. | `TestRevokeFamily_AlsoEndsTheTokenARotationInFlightInserts` |
| F-LOGOUT-04 | The cookies are cleared, on their own paths, whatever the API answered. | The browser must be signed out even when the API is not reachable. | `panel/lib/auth/cookies.test.ts` "expires each cookie on the path it was set on" pins the clearing; the route's always-clear has no test of its own ([open questions](../open-questions.md) Q-05) |

## 7. If this flow changes

| Affected | Why |
|---|---|
| [Session refresh](./refresh.md) | A revoked family is refused there. |
| [Auth](../modules/auth.md) M-AUTH-08 | The revoke and rotation ordering. |

## Open

- When the API cannot be reached the user is not told that the session still lives at the
  API until it expires (Q-05).
- Rate limits are counted per API process (Q-01).
