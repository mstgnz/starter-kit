---
title: Auth
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/service/auth.go api/internal/service/password.go api/internal/service/limits.go api/internal/handler/auth.go api/internal/handler/me.go api/internal/middleware/auth.go api/internal/repository/sessions.go api/internal/repository/action_tokens.go api/internal/platform/accesstoken api/internal/platform/security panel/lib/auth panel/app/api/auth
lang: en
export: pdf
export_toc: true
---

# Auth

> Proves who a staff member is: signs them in, keeps the session alive by rotation, ends it, and sets passwords.

## 1. Responsibility

- Signs a staff account in with email and password and issues a session: a 15-minute access token and a refresh token that rotates on every use.
- Rotates refresh tokens, recognises a stolen or replayed one, and ends a session on sign-out.
- Checks every access token on every protected request: signature, issuer, audience, expiry, the account's status and its token floor.
- Sets passwords: the caller's own change, the mailed reset link, and the completion of an invite or reset link.
- Rate limits its public routes, per client address and per account or family.

## 2. Boundary: what it is not responsible for

| Does not | Who does |
|---|---|
| Create accounts, send invitations, disable accounts | [users](./users.md) |
| Decide what a signed-in caller may do | [authorization](./authorization.md) |
| Hold the tokens in the browser | the panel's session routes, `panel/app/api/auth/`, which keep them in httpOnly cookies |
| Deliver the mail | the SMTP server, through the worker pool ([dependencies](../dependencies.md)) |

## 3. Data it owns

| Table | What it holds | Does anyone else write it |
|---|---|---|
| `refresh_tokens` | One row per refresh token; a family is one sign-in's rotation chain. Hashes only. | yes: [users](./users.md) revokes every family when it disables an account or changes its roles |
| `action_tokens` | Single-use set-password links, invite and reset. Hashes only. | yes: [users](./users.md) issues the invite link |

Why the cross-writes exist: [integration](../integration.md). Auth also writes four columns of
`users` (`password_hash`, `status` on invite completion, `email_verified_at`,
`tokens_valid_after`); that table belongs to users.

## 4. Contract it offers

| What | Kind | Used by |
|---|---|---|
| `POST /v1/auth/login` `{email, password}` returns a session | HTTP, public | panel `POST /api/auth/login` |
| `POST /v1/auth/refresh` `{refresh_token}` returns the next session | HTTP, public | panel `/api/auth/session/refresh` |
| `POST /v1/auth/logout` `{refresh_token}`, always 200 | HTTP, public | panel `POST /api/auth/session/logout` |
| `POST /v1/auth/password/forgot` `{email}`, always 202 | HTTP, public | panel `POST /api/auth/password/forgot` |
| `POST /v1/auth/password/complete` `{token, password}` | HTTP, public | panel `POST /api/auth/password/complete` |
| `POST /v1/me/password` `{current_password, new_password}` | HTTP, signed in | panel profile page, through the proxy |
| `AuthService.Authenticate(ctx, token)` returns a `Principal` | interface | `middleware.Authn`, on every route that is not public |

## 5. Invariants

| ID | Rule | Why it exists | Enforced in | Test |
|---|---|---|---|---|
| M-AUTH-01 | Every sign-in failure gets the same answer and costs the same bcrypt time: unknown address, account not active, wrong password. | A different answer or a faster one tells an attacker which addresses have accounts. | `api/internal/service/auth.go` `AuthService.Login`, `burn` | `api/internal/service/auth_test.go` `TestLogin_EveryFailureLooksTheSame` |
| M-AUTH-02 | A session is issued only for the password hash that was checked, on an account still active under the row lock. | A password changed between the check and the issue would otherwise sign in with the old one. | `api/internal/repository/sessions.go` `Store.IssueSession` | `TestLogin_PasswordChangedBetweenCheckAndLock`, `TestIssueSession_OnlyForTheCheckedActiveUser` |
| M-AUTH-03 | One refresh token is claimed once: concurrent uses of it issue exactly one new pair. | Two tabs or a retried request must not fork a family into two live sessions. | `Store.RotateSession`: one conditional `UPDATE ... WHERE used_at IS NULL AND revoked_at IS NULL AND expires_at > now` | `TestRotateSession_ConcurrentCallsHaveOneWinner`, `TestRefresh_ConcurrentUseOfOneTokenHasOneWinner`, `TestFlow_ConcurrentRefreshesGetOnePair` |
| M-AUTH-04 | A used token shown again within 30 seconds is refused and revokes nothing; shown later, it revokes its whole family. | Inside the grace it is a second tab; after it, the token was stolen or replayed. | `api/internal/service/auth.go` `AuthService.Refresh` | `TestRefresh_ReuseAfterGraceRevokesTheFamily`, `TestFlow_ReuseAfterTheGraceRevokesTheFamily` |
| M-AUTH-05 | No rotation moves a session past its absolute expiry: 90 days after sign-in, or 12 hours for a privileged account. Idle expiry is 30 days. | A stolen refresh token must not live forever by being used. | `AuthService.mint`, `AuthService.privileged` | `TestLogin_AbsoluteLifetimeByPrivilege`, `TestRefresh_NeverPastTheAbsoluteExpiry` |
| M-AUTH-06 | An access token issued at or before the account's token floor is refused, and so is any token of an account that is not active. | A password change, a disable or a role change must end access at once, not 15 minutes later. | `AuthService.Authenticate` | `TestAuthenticate_Floor`, `TestUpdate_StatusRules` |
| M-AUTH-07 | A floor move and a token issue for one account are ordered by the account's row lock, each reading the clock after the lock. | Without the order a token minted during a change can carry a time after the new floor and survive the change. | `api/internal/repository/users.go` `lockUserForIssue`, `lockUserForUpdate` | `api/internal/repository/repository_integration_test.go` `TestFloorAndIssueAreOrderedByTheUserRowLock` |
| M-AUTH-08 | A family revoke also ends the token a rotation in flight is inserting. | Otherwise sign-out during a refresh leaves one live token behind. | `api/internal/repository/sessions.go` `revokeFamily` | `TestRevokeFamily_AlsoEndsTheTokenARotationInFlightInserts` |
| M-AUTH-09 | A set-password link is single-use and lives one hour; a newer link supersedes the older; a link of a disabled account does nothing. | A mailed link sits in an inbox; every extra live link is another way in. | `api/internal/repository/action_tokens.go` `Store.IssueActionToken`, `Store.CompleteActionToken`; index `action_tokens_live_idx`; check `action_tokens_ttl` | `TestIssueActionToken_SupersedesAndChecksTheStatus`, `TestCompleteActionToken`, `TestReset_ANewLinkSupersedesTheOld`, `TestReset_ExpiredLink` |
| M-AUTH-10 | A reset request gets the same answer for every address, and only an active account is mailed. | The forgot form must not reveal which addresses have accounts, and must not wake an invited or disabled one. | `api/internal/service/password.go` `PasswordService.RequestReset` | `TestRequestReset_SendsOnlyToActiveAccounts` |
| M-AUTH-11 | A password change, a completed reset or a completed invite ends every session of the account and moves its floor. | Whoever held the old password, or a session made with it, must be out. | `api/internal/repository/users.go` `Store.ChangePassword`; `Store.CompleteActionToken` | `TestChangePassword_EndsEverySession`, `TestReset_LinkSetsThePasswordOnce`, `TestFlow_PasswordChangeEndsEverySession` |
| M-AUTH-12 | No token is stored in the clear: refresh and action tokens as SHA-256 of 32 random bytes, passwords as bcrypt at cost 12 or more. | A copy of the database must not be a set of working credentials. | `api/internal/platform/security` `NewOpaqueToken`, `HashToken`; `api/internal/service/password.go` `hashPassword` | `TestOpaqueToken_ShapeAndHash`; `api/internal/service/auth_test.go` `TestMain` refuses a cost under 12 |
| M-AUTH-13 | The set-password token travels in the URL fragment, and the page removes it from the address bar on load. | A fragment never reaches a server log or a `Referer` header. | `api/internal/service/password.go` `Links.SetPassword`; `panel/app/[locale]/(auth)/set-password/SetPasswordForm.tsx` | `TestLinks_TokenRidesInTheFragment` |

Rules that bind more than one module live in the [rule sets](../rules/README.md).

## 6. State machine

A refresh token:

| From | To | Triggered by | Who may | Reversible |
|---|---|---|---|---|
| live | used | a refresh with it (rotation) | whoever holds the token | no |
| live | revoked | sign-out, reuse after the grace, password change, reset, disable, role change | the holder, or the API on those events | no |
| used | revoked | the same family revoke | the API | no |

A set-password link:

| From | To | Triggered by | Who may | Reversible |
|---|---|---|---|---|
| live | used | completing it, or a newer link for the same account and purpose | whoever holds the link; the API on a new issue | no |

Every transition not listed is refused: a used or revoked token is never live again, and an
expired one is never claimed. Where the code refuses it: `Store.RotateSession` (the
conditional claim), `Store.CompleteActionToken`.

## 7. Flows

- [Sign in](../flows/login.md)
- [Session refresh](../flows/refresh.md)
- [Sign out](../flows/logout.md)
- [Invite and password reset](../flows/invite-and-reset.md)

## 8. Known limits

- Rate limits are counted in each API process. With several instances, each allows the full
  limit ([open questions](../open-questions.md) Q-01).
- No second factor, and no list of a user's sessions to end one by one.
- The password rule is length only, 12 to 72 bytes. There is no check against a breach list
  (Q-03).

## Open

See [open questions](../open-questions.md) Q-01 and Q-03.
