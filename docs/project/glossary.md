---
title: Glossary
audience: internal
status: draft
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: api/internal/domain api/internal/service/catalogue.go struct.sql
lang: en
export: pdf
---

# Glossary

> One term, one meaning. The domain word, its name in the code, and what it means.

<!--
  Rule: once a term is here, the concept is never called anything else, anywhere: code,
  database, panel, contract.

  The kit has no local-language vocabulary of its own, so the "Local term" column is empty.
  A project built on the kit fills it with the words its users say.
-->

| Term | Local term | Name in code | Meaning | Where it lives |
|---|---|---|---|---|
| Staff account | - | `domain.User`, table `users` | A person who signs in to the panel. The kit has no other kind of account. | `api/internal/domain/user.go` |
| Status | - | `domain.UserStatus`: `invited`, `active`, `disabled` | Where a staff account is in its life. Only `active` can sign in. | `users.status` |
| Superuser | - | `users.is_superuser`, `Principal.IsSuperuser` | A staff account that passes every permission check and that no other account may change. Created only from the command line. | `api/cmd/api/main.go` `invite-admin` |
| Permission | - | a catalogue key such as `users.invite` | One business verb the API checks before it runs a route. | `api/internal/service/catalogue.go` `Catalogue` |
| Catalogue | - | `service.Catalogue` | Every permission the API checks. Written to `grantz_permissions` at every boot. | `api/internal/service/catalogue.go` |
| Role | - | `domain.Role`, table `grantz_roles` | A named set of permissions given to staff accounts. `admin` and `viewer` are seeded. | `api/internal/service/catalogue.go` `DefaultRoles` |
| Privileged account | - | `service.PrivilegedPermissions` | A superuser, or an account that holds `users.invite`, `users.update` or `users.assign_roles`. Its session ends 12 hours after sign-in. | `api/internal/service/auth.go` `privileged` |
| Session | - | a refresh token family, `family_id` | Everything one sign-in produced: one family of refresh tokens and the access tokens minted from it. | `refresh_tokens.family_id` |
| Access token | - | `accesstoken.Issuer` | A signed JWT that lives 15 minutes and proves who the caller is. Never stored by the API. | `api/internal/platform/accesstoken` |
| Refresh token | - | `domain.RefreshToken`, table `refresh_tokens` | An opaque 32-byte token that buys the next access token. The API keeps only its SHA-256 hash. | `api/internal/repository/sessions.go` |
| Rotation | - | `Store.RotateSession` | Using a refresh token: it is marked used and the next token of its family is issued, once. | `api/internal/repository/sessions.go` |
| Reuse grace | - | `service.RefreshReuseGrace` | 30 seconds after a rotation in which the old token, shown again, is refused without revoking anything. | `api/internal/service/auth.go` |
| Token floor | - | `users.tokens_valid_after` | The moment before which every access token of the account is refused. Moving it ends access at once. | `api/internal/service/auth.go` `Authenticate` |
| Set-password link | - | `domain.PurposeInvite`, `domain.PurposeReset`, table `action_tokens` | A single-use mailed link, live for one hour, that sets a password. An invite link also activates the account. | `api/internal/repository/action_tokens.go` |
| Target guard | - | `UserService.guardTarget` | The check that a caller changes only accounts below it: never a superuser, never itself, never an account with a permission the caller lacks. | `api/internal/service/users.go` |
| Security event | - | level `security` in `system_logs` | A kept log line for a sign-in, a refusal, a role change or a limit hit. Never carries a token or a password. | `api/internal/platform/logger` |
| Envelope | - | `response` package | The one JSON shape of every API answer: `success`, `code`, `lang_code`, `message`, `data`. | `api/internal/platform/response` |
| Lang code | - | `lang_code` | The machine code in the envelope that the panel turns into a message in the reader's language. | `api/internal/handler/langcodes.go` |
| Panel session routes | - | `panel/app/api/auth/` | The panel's own route handlers that hold the tokens in httpOnly cookies, so the browser never sees a token. | `panel/app/api/auth/` |
| Trusted proxy hops | - | `TRUSTED_PROXY_HOPS` | How many proxies in front of a service append to `X-Forwarded-For`. The client address is read that many entries from the right. | `api/internal/platform/clientip`, `panel/lib/http/clientip.ts` |

## Pairs that get confused

| This | Is not | Difference |
|---|---|---|
| Superuser | the `admin` role | The superuser is a flag on the account and passes every check; `admin` is a role that holds the five catalogue permissions, and its holder still cannot change a superuser. |
| Access token | refresh token | The access token proves identity for 15 minutes and is checked on every request; the refresh token is only ever sent to the refresh and logout routes. |
| Sign out | ending every session | Sign out ends one family. A password change, a reset, a role change or a disable ends every family and moves the token floor. |
| Invite link | reset link | Same table, same page, same one-hour life. An invite is for an `invited` account and activates it; a reset is for an `active` account. |
| `disabled` | `invited` | A disabled account had a password and was stopped by staff; an invited account never set one. Only a disabled account can be re-enabled by staff. |
| Kept log | request log | The kept log is `system_logs`: warnings, errors and security events, in the database. The request log is one stdout line per request and is not kept by the API. |

## Words we do not use

| Word | Why not | Use instead |
|---|---|---|
| Customer, member | The kit has no end-user accounts; every account is staff. | staff account |
| Admin, for a superuser | `admin` is a role name; mixing the two hides that a superuser is outside the role system. | superuser |
| Session id | No session is stored server-side by id; a session is a token family. | session, family |
| Ban, delete user | Accounts are never deleted by the API; staff disable them, and history stays. | disable |
