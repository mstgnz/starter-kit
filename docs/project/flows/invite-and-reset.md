---
title: Invite and password reset
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/service/users.go api/internal/service/password.go api/internal/handler/users.go api/internal/handler/auth.go api/internal/repository/action_tokens.go api/internal/platform/worker api/internal/platform/mail panel/app/api/auth/password
lang: en
export: pdf
export_toc: true
---

# Invite and password reset

> Starts when staff invite someone, someone asks for a reset, or the operator creates a superuser, and ends when the recipient sets a password through the one-hour link in the mail.

## 1. Summary

| | |
|---|---|
| Trigger | the invite form or the resend button; the forgot-password form; `api invite-admin` on the command line |
| Started by | a holder of `users.invite`; anyone who knows an address; the operator ([actors](../actors.md)) |
| Modules involved | [users](../modules/users.md), [auth](../modules/auth.md), [authorization](../modules/authorization.md) (the route permission) |
| Successful outcome | the account has a password, is `active`, its address is verified, every earlier session and link of it is ended; the recipient is on the sign-in page |
| Typical duration | the request returns at once; the mail leaves within seconds; the link lives one hour |

## 2. Diagram

```mermaid
flowchart TD
    subgraph Start["Who starts it"]
        S1["Staff with users.invite: invite, or resend"]
        S2["Anyone: forgot-password form"]
        S3["Operator: api invite-admin"]
    end
    subgraph Users["API: users"]
        U1{"Valid input, invite_ip limit, permission, target guard on resend"}
        U2{"invite_user and invite_target limits"}
        U3["Create the invited account"]
        U4{"Issue the invite link: still invited, no issue in flight?"}
        X1["Error answer: 4xx, no mail"]
    end
    subgraph Auth["API: auth"]
        P0{"forgot_ip limit"}
        P1{"forgot_email limit"}
        P2["202 at once"]
        P3{"Account found and active?"}
        P4["Issue the reset link, the old one superseded"]
        NOM["No mail: auth.reset_unknown or auth.reset_not_active"]
        C1{"Password 12 to 72 bytes, link well formed?"}
        C2{"Link live and account not disabled?"}
        C3["Set password, activate, verify address, move floor, revoke sessions, use every live link"]
    end
    subgraph Mail["Worker pool and SMTP"]
        M1["Send the mail, token in the URL fragment"]
        MF["Kept error or warning, no retry"]
    end
    subgraph Recipient["Recipient: panel set-password page"]
        R1["Open the link, the token leaves the address bar"]
        R2["Submit the new password"]
        R3["Sign-in page: password set"]
        RE["The link is invalid or has expired"]
    end
    S1 --> U1
    U1 -- "refused" --> X1
    U1 --> U2
    U2 -- "over" --> X1
    U2 -- "invite" --> U3 --> U4
    U2 -- "resend" --> U4
    U4 -- "409" --> X1
    U4 --> M1
    S3 -- "no limits, mail sent before it returns" --> U3
    S2 --> P0
    P0 -- "over: 429" --> X1
    P0 --> P1
    P1 -- "over: dropped silently" --> P2
    P1 --> P2
    P2 -- "worker" --> P3
    P3 -- "no" --> NOM
    P3 -- "yes" --> P4 --> M1
    M1 -- "queue full or SMTP down" --> MF
    M1 --> R1 --> R2 --> C1
    C1 -- "no: 422 or 400" --> R2
    C1 -- "yes" --> C2
    C2 -- "no: auth.token_rejected" --> RE
    C2 -- "yes: auth.token_completed" --> C3 --> R3
```

## 3. Steps

| # | Step | Module | Note |
|---|---|---|---|
| 1 | Invite: `POST /v1/users {email, name}`. The router counts `invite_ip` and checks `users.invite`; the service validates the input. | users | `UserService.Invite` |
| 2 | The service counts the mail under the caller, 30 an hour, and under the invited address, 3 an hour. A limited invite creates nothing. | users | `limitInvite` |
| 3 | It creates the account, `invited`, with no password and no role, and logs `users.invited`. | users | `Store.CreateUser` |
| 4 | Resend: `POST /v1/users/{id}/invite` passes the target guard, requires the account still `invited`, and counts the same two limits. | users | `UserService.ResendInvite` |
| 5 | The link: under the account's row lock, the live link of the same purpose is marked used and a new one inserted, valid one hour. A concurrent issue loses on the partial unique index and gets 409. | users, auth | `Store.IssueActionToken` |
| 6 | The mail is handed to the worker pool, off the request path; the request answers at once. | users | `sendInvite` |
| 7 | Reset: `POST /v1/auth/password/forgot {email}`. The router counts `forgot_ip`; the service counts `forgot_email`, 3 an hour, and over it drops the request silently. The answer is always 202. | auth | `PasswordService.RequestReset` |
| 8 | In the worker: an unknown or inactive address gets no mail and a security event; an active one gets a reset link, issued as in step 5, and the mail. | auth | `sendReset` |
| 9 | Superuser: `api invite-admin -email E -name N` creates a superuser account and issues its link like step 5, then sends the mail before it returns, so the operator sees a failure. | users | `UserService.InviteSuperuser` |
| 10 | The recipient opens `/<locale>/set-password#token=...`. The page reads the token and removes the fragment from the address bar and the history entry. | panel | `SetPasswordForm.tsx` |
| 11 | The page posts `{token, password}` to the panel's route, which forwards it like sign-in. | panel | `panel/app/api/auth/password/complete/route.ts` |
| 12 | The service checks the password policy and the token's shape before any database work, then completes the link in one transaction: password set, `active`, `email_verified_at`, floor moved, every other live link of the account used, every session revoked. A disabled account's link is refused. | auth | `PasswordService.CompleteToken`, `Store.CompleteActionToken` |
| 13 | The panel opens the sign-in page with a notice. Nobody is signed in by the link; the recipient signs in with the new password. An invited account holds no role until staff assign one. | panel | `fullLoad` to `/login?notice=passwordSet` |

## 4. Failure paths

| Where | What breaks | What the system does | What the user sees | Is work lost |
|---|---|---|---|---|
| 1 | Bad email or name; address taken | 422 with the field; 409 `EMAIL_TAKEN` | the form error | no |
| 1, 4 | No permission; target above the caller | 403; `authz.denied` or `TARGET_ABOVE` | the error | no |
| 1, 2, 4 | A limit is reached | 429 with `Retry-After`; `ratelimit.hit`; no account, no mail | "too many requests" | no |
| 4 | The account is no longer invited | 409 `NOT_INVITED` | the error | no |
| 5 | Two issues for one account at once | the loser gets 409 `INVITE_IN_FLIGHT`; the winner's link stands | "an invitation is being sent" | no |
| 6, 8 | The worker queue is full | the mail is dropped; warning `mail.dropped` or `auth.reset_dropped` kept | nothing: the invite shows as sent; the reset answer is 202 as always | the mail; staff resend, the user asks again |
| 6, 8 | SMTP refuses or times out | error `mail.send_failed` kept; no retry | as above | the mail; the link is live but undelivered |
| 7 | `forgot_ip` limit reached | 429 | "too many requests" | no |
| 8 | Unknown or inactive address | no mail; `auth.reset_unknown` or `auth.reset_not_active` | the same 202 as everyone | no |
| 9 | Address taken, bad input, token or mail failure | the command exits with the error | the operator sees it | after a token or mail failure the account exists, `invited`, with no delivered link. Running the command again answers `EMAIL_TAKEN`, a reset needs an active account, and only a superuser may resend. The way out is another address, or removing the row by a reviewed hand-run write (Q-06). |
| 12 | Weak password | 422 `WEAK_PASSWORD` | the field error; the link is still live | no |
| 12 | Malformed, unknown, used, superseded or expired link; disabled account | 400 `INVALID_TOKEN`; `auth.token_rejected` | "the link is invalid or has expired", with a way to ask for a new one | no |

## 5. Idempotency

| | |
|---|---|
| If it runs twice | A second invite for the same address is 409 `EMAIL_TAKEN`. A second resend or reset supersedes the first link: only the newest works. A second completion of one link is refused. |
| Guarded by | `users.email` UNIQUE; the partial unique index `action_tokens_live_idx` under the account's row lock; the `used_at IS NULL` condition of the completion |
| Enforced in | `api/internal/repository/action_tokens.go` `Store.IssueActionToken`, `Store.CompleteActionToken` |
| Test | `TestIssueActionToken_SupersedesAndChecksTheStatus`, `TestReset_ANewLinkSupersedesTheOld`, `TestReset_LinkSetsThePasswordOnce` |

## 6. Invariants

| ID | Rule | Why it exists | Test |
|---|---|---|---|
| F-INVITE-AND-RESET-01 | The link's token travels only in the URL fragment, and the page removes it from the address bar on load. | A fragment never reaches a server log, a proxy or a `Referer`. | `TestLinks_TokenRidesInTheFragment` |
| F-INVITE-AND-RESET-02 | The forgot form answers 202 for every address, at the same speed; only an active account is mailed. | The form must not reveal which addresses have accounts. | `TestRequestReset_SendsOnlyToActiveAccounts`, `TestFlow_DisableThenResetByMail` |
| F-INVITE-AND-RESET-03 | A link works once; afterwards, and after a newer link, it is refused. | A mailed link sits in an inbox long after it is used. | `TestReset_LinkSetsThePasswordOnce`, `TestFlow_InviteToSignedInStaffWithItsPermissions` |
| F-INVITE-AND-RESET-04 | Completing a link ends every session of the account and moves its floor. | Whoever was signed in with the old password must be out. | `TestCompleteActionToken` |
| F-INVITE-AND-RESET-05 | A delivery failure is kept as an error or warning and never reaches the person who asked for a reset. | The answer must not change with whether the account exists or the mail server is up. | `TestRequestReset_FailuresAreLoggedNotReturned`, `TestInvite_DeliveryProblemsAreLogged` |
| F-INVITE-AND-RESET-06 | The command-line superuser invite sends its mail before returning. | The operator is the only one who can act on a failure, and there is no other superuser yet to resend. | `TestInviteSuperuser_SendsSynchronously` |

## 7. If this flow changes

| Affected | Why |
|---|---|
| [Users](../modules/users.md) M-USERS-05, M-USERS-07 | Activation only by the link; invite mail limits. |
| [Auth](../modules/auth.md) M-AUTH-09, M-AUTH-10, M-AUTH-11, M-AUTH-13 | Link lifetime, reset answers, session end, fragment. |
| [External dependencies](../dependencies.md) | The SMTP server carries every link. |
| `panel/messages/*.json` | The `setPassword` and error messages the recipient reads. |

## Open

- A failed mail is not retried; staff resend or the user asks again (Q-02).
- An invited account that staff disable cannot be re-invited (Q-04).
- A first superuser whose mail failed cannot be re-invited from the command line (Q-06).
