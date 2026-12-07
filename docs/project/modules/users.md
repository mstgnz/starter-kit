---
title: Users
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/service/users.go api/internal/handler/users.go api/internal/handler/me.go api/internal/repository/users.go api/internal/domain/user.go api/cmd/api/main.go
lang: en
export: pdf
export_toc: true
---

# Users

> Manages staff accounts: invites them, lists them, renames, disables and re-enables them, and replaces their roles.

## 1. Responsibility

- Lists staff accounts by keyset pages of at most 100, and shows one with its role keys.
- Invites a staff member by email: creates an `invited` account with no password and no role, and mails its set-password link. Resends the link while the account is still invited.
- Renames an account, and moves it between `active` and `disabled`. Disabling ends every session at once.
- Replaces an account's roles, which ends its sessions so the new access applies from the next sign-in.
- Creates a superuser from the command line (`api invite-admin`), the only way one comes to exist.

## 2. Boundary: what it is not responsible for

| Does not | Who does |
|---|---|
| Set or check a password, issue or end a single session | [auth](./auth.md) |
| Define permissions, seed roles, decide whether a route may run | [authorization](./authorization.md) |
| Deliver the mail | the SMTP server, through the worker pool ([dependencies](../dependencies.md)) |
| Delete an account | nobody: accounts are disabled, never deleted ([charter](../charter.md) §3) |

## 3. Data it owns

| Table | What it holds | Does anyone else write it |
|---|---|---|
| `users` | One row per staff account: email, name, status, superuser flag, password hash, token floor. | yes: [auth](./auth.md) writes the password hash, the floor, `email_verified_at`, and `status` when an invite is completed |

Users also writes three tables it does not own, each for a reason given in
[integration](../integration.md): `grantz_user_roles` (role assignment), `refresh_tokens`
(revocation on disable and role change) and `action_tokens` (the invite link).

## 4. Contract it offers

| What | Kind | Used by |
|---|---|---|
| `GET /v1/me` returns the caller and every permission it holds | HTTP, signed in, no permission | panel, on every page |
| `GET /v1/users?after=<id>&limit=<1..100>` returns `{items, pagination: {next_cursor}}` | HTTP, `users.read` | panel users list |
| `GET /v1/users/{id}` returns the account and its role keys | HTTP, `users.read` | panel user page |
| `POST /v1/users` `{email, name}` invites | HTTP, `users.invite`, rate limited | panel invite form |
| `POST /v1/users/{id}/invite` resends the link | HTTP, `users.invite`, rate limited | panel user page |
| `PATCH /v1/users/{id}` `{name?, status?}` | HTTP, `users.update` | panel user page |
| `PUT /v1/users/{id}/roles` `{roles}` replaces the roles | HTTP, `users.assign_roles` | panel roles form |
| `GET /v1/roles` lists the active roles with their permissions | HTTP, `roles.read` | panel roles form |
| `api invite-admin -email E -name N` creates a superuser and mails its link | command line | the operator, once per environment |

## 5. Invariants

| ID | Rule | Why it exists | Enforced in | Test |
|---|---|---|---|---|
| M-USERS-01 | Nobody changes their own status or roles; a superuser included. | A self-disable can lock out the last administrator; a self-grant is escalation. | `api/internal/service/users.go` `UserService.Update`, `UserService.SetRoles` | `TestUpdate_TargetGuard`, `TestSetRoles` |
| M-USERS-02 | A caller who is not a superuser cannot change a superuser, nor an account holding any permission the caller lacks. | An administrator must never disable or demote the account above it. | `UserService.guardTarget` | `TestUpdate_TargetGuard`, `TestSetRoles` |
| M-USERS-03 | A caller who is not a superuser grants only roles whose every permission it holds itself. | Otherwise an account with `users.assign_roles` alone could grant `admin`. | `UserService.SetRoles` | `TestSetRoles` |
| M-USERS-04 | A disable and a role change end every session of the account and move its token floor, in the same transaction as the change. | A change that leaves a working session behind has not happened yet for the person holding it. | `api/internal/repository/users.go` `Store.UpdateUser`, `Store.ReplaceUserRoles`, `revokeUserSessions` | `TestUpdateUser_DisablingEndsEverySession`, `TestReplaceUserRoles_EndsSessionsAndRollsBackAsOne`, `TestFlow_RoleChangeEndsAccessAndALoginRightAfterWorks` |
| M-USERS-05 | An invited account becomes active only by setting its password through its link; staff cannot activate it. | An active account without a password is one whose owner never proved the mailbox. | `UserService.Update` (`ErrCannotActivateInvited`); check `users_active_has_password` | `TestUpdate_StatusRules` |
| M-USERS-06 | One email address, one account; the address is stored lower case. | Two accounts on one mailbox split its history and its access. | `validate.NormalizeEmail`; `users.email` UNIQUE and its lower-case check | `TestUsers_CreateReadAndTheUniqueEmail` |
| M-USERS-07 | Invitation mails are limited per caller, 30 an hour, and per invited address, 3 an hour; a limited invite creates no account. | The invite form sends mail to any address the caller types. | `UserService.limitInvite` | `TestInviteMails_AreLimitedPerCallerAndPerAddress` |
| M-USERS-08 | An account in an answer never carries its password hash or its token floor. | Neither is the reader's business, and a hash is an offline guessing target. | `api/internal/handler/handler.go` `toUserDTO` | `TestUserDTO_NeverCarriesTheHashOrTheFloor` |
| M-USERS-09 | A list page holds at most 100 accounts and pages by keyset, never by offset. | The list grows with the company; an offset page reads and discards every row before it. | `UserService.List`, `Store.ListUsers` | `TestList_PageSizeBounds`, `TestListUsers_WalksKeysetPages` |

Rules that bind more than one module live in the [rule sets](../rules/README.md).

## 6. State machine

`users.status`:

| From | To | Triggered by | Who may | Reversible |
|---|---|---|---|---|
| none | `invited` | an invitation, or `api invite-admin` | a holder of `users.invite`; the operator for a superuser | no: there is no delete |
| `invited` | `active` | the invite link completed with a password | whoever holds the link | through `disabled` |
| `active` | `disabled` | `PATCH /v1/users/{id}` with `status: disabled` | a holder of `users.update`, past the target guard, never on itself | yes |
| `disabled` | `active` | `PATCH /v1/users/{id}` with `status: active` | the same, and only when the account has a password | yes |
| `invited` | `disabled` | `PATCH /v1/users/{id}` with `status: disabled` | a holder of `users.update`, past the target guard | no, see §8 |

Every transition not listed is refused. Where the code refuses it: `UserService.Update`
(`ErrInvalidStatus`, `ErrCannotTargetSelf`, `ErrCannotActivateInvited`) and the check
`users_active_has_password`.

## 7. Flows

- [Invite and password reset](../flows/invite-and-reset.md)
- [Session refresh](../flows/refresh.md), which a disable or a role change ends

## 8. Known limits

- An invited account that staff disable has no way back: it has no password, so it cannot be
  re-enabled, and it is no longer `invited`, so its link cannot be resent. Its address stays
  taken. [Open questions](../open-questions.md) Q-04.
- A superuser can be changed only by another superuser, and the panel offers no way to
  create a second one: the command line does.

## Open

See [open questions](../open-questions.md) Q-04.
