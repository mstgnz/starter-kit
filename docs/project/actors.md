---
title: Actors and roles
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/service/users.go api/internal/service/catalogue.go api/internal/middleware/auth.go api/internal/router/router.go api/cmd/api/main.go
lang: en
export: pdf
---

# Actors and roles

> Who interacts with the system, and who may do what.

## Actors

| Actor | Human | Comes from | Does |
|---|---|---|---|
| Staff member | yes | the panel, in a browser | signs in and works within the permissions of its roles |
| Superuser | yes | the panel; created on the command line | everything the API offers, on any account |
| Operator | yes | a shell on the API host or container | creates a superuser with `api invite-admin`; runs migrations and the role script |
| Link recipient | yes | an invite or reset mail | sets a password on the set-password page |
| Site visitor | yes | the public site, `web/` | reads public pages; has no account and never reaches the API |
| Panel | no | the Next.js server of `panel/` | holds the tokens in httpOnly cookies and calls the API for the browser |
| Scheduler | no | inside the API, hourly, in production only | deletes refresh and action tokens a day past expiry, and kept logs past retention |
| Worker pool | no | inside the API, 4 workers, a queue of 256 | sends mail off the request path |
| SMTP server | no | outside | delivers every invite and reset mail |
| Reverse proxy | no | in front of the panel or the API | appends to `X-Forwarded-For`; `TRUSTED_PROXY_HOPS` says how many there are |

## Roles

| Role | Value in code | Assigned by | How many may hold it |
|---|---|---|---|
| Superuser | `users.is_superuser = true` | the operator, `api invite-admin` | any number; outside the role system |
| Administrator | role `admin`: all five catalogue permissions | a superuser, or an account whose permissions cover all five | any number |
| Viewer | role `viewer`: `users.read` | a holder of `users.assign_roles`, or a superuser | any number |
| No role | an account with no row in `grantz_user_roles` | the default: every invited account starts here | any number |

A project adds roles in the database; any role is a set of catalogue keys
([authorization](./modules/authorization.md)).

## Permission matrix

Every cell assumes an `active` account. An invited or disabled account cannot sign in.

| Action | Superuser | Admin | Viewer | No role |
|---|---|---|---|---|
| Sign in, refresh, sign out | yes | yes | yes | yes |
| Read own account and permissions (`GET /v1/me`) | yes | yes | yes | yes |
| Change own password | yes | yes | yes | yes |
| List and view accounts (`users.read`) | yes | yes | yes | no |
| Invite (`users.invite`) | yes | yes | no | no |
| Resend an invite (`users.invite`) | yes | if the target is not above it | no | no |
| Rename, disable, re-enable (`users.update`) | yes; never its own status | if the target is not above it; never its own status | no | no |
| Replace roles (`users.assign_roles`) | yes; never its own | if the target is not above it, never its own, and only roles within its own permissions | no | no |
| List roles (`roles.read`) | yes | yes | no | no |
| Create a superuser | no: the command line only | no | no | no |
| Edit a role or the catalogue | no route; done in the database and in code | no | no | no |
| Delete an account | no route | no | no | no |

"Above it" means a superuser, or an account holding any permission the caller lacks.

### Targeting the role above

The role above an administrator is the superuser; above any account is one that holds a
permission it lacks. Every row is pinned by `TestUpdate_TargetGuard` or `TestSetRoles`.

| Action | Can an admin target a superuser, or a wider account | Where the code refuses it |
|---|---|---|
| Disable, re-enable, rename | no | `api/internal/service/users.go` `UserService.guardTarget` (`ErrTargetAbove`), from `UserService.Update` |
| Replace roles | no | `guardTarget`, from `UserService.SetRoles` |
| Grant a role wider than its own permissions | no | `UserService.SetRoles` (`ErrRoleAboveCaller`) |
| Resend an invite | no | `guardTarget`, from `UserService.ResendInvite` |
| Change its own status or roles | no | `UserService.Update`, `UserService.SetRoles` (`ErrCannotTargetSelf`) |
| Reset another account's password | not possible: no route lets staff set or reset someone else's password; a reset link goes only to the address owner | no route exists |

A superuser passes the target guard, so one superuser can disable or demote another. That is
deliberate: the superuser is the top of the system, and the command line is the recovery
path.
