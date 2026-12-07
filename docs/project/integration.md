---
title: Integration and data ownership
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/repository api/internal/service api/internal/middleware/auth.go api/internal/router/router.go api/cmd/api/main.go
lang: en
export: pdf
export_toc: true
---

# Integration and data ownership

> How the modules connect, and who writes which data.

<!--
  The modules share one repository package and one database. A boundary here is therefore a
  rule about which service calls which repository method, kept by review and by the tests
  named below, not by the compiler.
-->

## Dependency map

The panel is a client, not a module; it is drawn because every module is reached through it.

```mermaid
flowchart LR
    PANEL["Panel (client)"] -->|"HTTP: /v1/auth/*, /v1/me/password"| AUTH["auth"]
    PANEL -->|"HTTP: /v1/me, /v1/users, /v1/roles"| USERS["users"]
    USERS -->|"interface: UserPermissions"| AUTHZ["authorization"]
    AUTH -->|"interface: UserPermissions"| AUTHZ
    AUTHZ -->|"context: Principal from Authn"| AUTH
    USERS -->|"repository: IssueActionToken, revoke"| AUTH
```

## Contracts

| Caller | Called | Kind | Contract | If it breaks |
|---|---|---|---|---|
| panel | auth | sync HTTP | `POST /v1/auth/login`, `/refresh`, `/logout`, `/password/forgot`, `/password/complete`, `POST /v1/me/password` | The panel shows "the API cannot be reached". A failed refresh never clears the cookies, so the session survives the outage. |
| panel | users | sync HTTP | `GET /v1/me`, the `/v1/users` routes, `GET /v1/roles` | Pages show their error state; no change is half-made, each call is one transaction. |
| every protected route | auth | direct call | `AuthService.Authenticate(ctx, token)` returns a `Principal`, through `middleware.Authn` | A database error is a logged 500; no request passes unauthenticated. |
| every staff route | authorization | middleware | `Permissions.Require(key)` | A grant that cannot be read is a logged 500; never a pass ([M-AUTHORIZATION-02](./modules/authorization.md)). |
| authorization | auth | context value | the `Principal` that `Authn` stores; read by the grantz `UserID` and `Superuser` hooks | No principal is a 401. |
| users | authorization | direct call | `permissionReader.UserPermissions(ctx, id)`, for `/v1/me`, the target guard and the role-grant check | The change is refused with a 500 and nothing is written. |
| auth | authorization | direct call | `permissionReader.UserPermissions(ctx, id)`, for the privileged-session check | Sign-in and refresh fail with a 500; no session is issued with the wrong lifetime. |
| users | auth | shared repository and code | `Store.IssueActionToken` for the invite link; `Links.SetPassword` and `inviteMail` | The invite answers 409 or 500; an account never holds two live links. |
| auth, users | mail | worker pool task | `mail.Sender.Send`, off the request path | See [dependencies](./dependencies.md). |

## Data ownership

| Table | Owner | Read by | Written by |
|---|---|---|---|
| `users` | users | every module | users; **auth** (`password_hash`, `status` on invite completion, `email_verified_at`, `tokens_valid_after`) |
| `refresh_tokens` | auth | auth | auth; **users** (revocation) |
| `action_tokens` | auth | auth | auth; **users** (the invite link) |
| `grantz_permissions` | authorization | authorization | authorization, at boot |
| `grantz_roles`, `grantz_role_permissions` | authorization | authorization, users (role lookup) | authorization, the first boot only |
| `grantz_user_roles` | authorization | authorization, users (`UserRoleKeys`) | **users** only |
| `grantz_user_permissions` | authorization | authorization | nobody in this version |
| `system_logs` | the platform logger | operators | every module, through the logger; the scheduler deletes past retention |

Why each cross-write exists:

- **auth writes `users`.** Setting a password and moving the token floor must happen under
  the same row lock as the session work ([M-AUTH-07](./modules/auth.md)), inside the
  transaction that consumes the link or checks the old hash: `Store.ChangePassword`,
  `Store.CompleteActionToken`.
- **users writes `refresh_tokens`.** The revoke commits in the same transaction as the
  disable or the role change ([M-USERS-04](./modules/users.md)). A separate call into auth
  would leave a moment where the account is disabled and a session still works:
  `Store.UpdateUser`, `Store.ReplaceUserRoles`, both through `revokeUserSessions`.
- **users writes `action_tokens`.** Invite and reset share one table, one partial unique
  index and one completion path. Users issues through the same `Store.IssueActionToken` that
  auth uses, so the supersede and status rules live in one place.
- **users writes `grantz_user_roles`, and is its only writer.** Assigning roles is a users
  action behind the target guard, and it moves the floor and revokes sessions in the same
  transaction.
- **authorization never writes an account or a session.**

## Cycles

auth and authorization depend on each other. Auth asks authorization whether an account is
privileged, to pick the session lifetime; authorization reads the caller auth proved. The
cycle is broken twice: auth sees authorization only through the one-method
`permissionReader` interface it declares, and authorization reads auth's result only as a
context value (`middleware.WithPrincipal`, `PrincipalUserID`, `PrincipalIsSuperuser`). No
package imports the other's service.

## Flows run together

| Flow | Modules involved | Started by |
|---|---|---|
| [Sign in](./flows/login.md) | auth, authorization | a staff member on the panel sign-in page |
| [Session refresh](./flows/refresh.md) | auth, authorization | the panel, when the access token is ending or a call got 401 |
| [Sign out](./flows/logout.md) | auth | a staff member |
| [Invite and password reset](./flows/invite-and-reset.md) | users, auth, authorization | a holder of `users.invite`; anyone on the forgot-password form; the operator for a superuser |
