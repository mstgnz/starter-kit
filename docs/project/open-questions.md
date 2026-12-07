---
title: Open questions
audience: internal
status: draft
owner: mstgnz
updated: 2026-12-07
lang: en
export: pdf
---

# Open questions

> What is not decided. An uncertainty that is not here quietly turns into the easiest
> answer.

## Open

| ID | Question | Who decides | By when | Waiting work |
|---|---|---|---|---|
| Q-01 | Rate limits are counted in memory, per API process. With several API instances each counts alone, so a client gets the limit once per instance. Which shared store, and when? | the owner | before a project runs more than one API instance | a shared `ratelimit.Store` (Redis or PostgreSQL); the interface is the seam, nothing else changes |
| Q-02 | A mail that fails or is dropped from a full queue is not retried. Is a kept error enough, or do mails need an outbox? | the owner | not blocking | an outbox table with a retry job, or a provider with its own retry |
| Q-03 | Passwords are not checked against a list of breached passwords. Add the check? | the owner | not blocking | a check in the password policy; it adds an outside service or a local list |
| Q-04 | Staff can disable an `invited` account. It then cannot be re-enabled (no password), re-invited (not invited) or reset (not active), and its address stays taken. Refuse that disable, or allow a way back? | the owner | not blocking | `UserService.Update` refuses invited to disabled, or a resend accepts a disabled account that never set a password |
| Q-05 | When sign-out cannot reach the API, the panel clears the cookies and opens sign-in without saying the session lives on at the API until it expires. Also, the logout route's always-clear has no test of its own. | the owner | not blocking | the sign-out button shows the failure; a route test pins the clearing |
| Q-06 | If the mail of the first superuser invite fails, `invite-admin` cannot be run again for that address, and no one can resend. | the owner | not blocking | `invite-admin` reissues the link for an existing invited superuser |
| Q-07 | The panel's 1 MiB body cap (R-SECURITY-19) has no test of its own. | the owner | not blocking | a unit test for `readCapped`: declared length and streamed length |
| Q-08 | Over plain http on a host other than localhost (a LAN address, a compose host name), browsers send no `Sec-Fetch-Site`, so the panel refuses every POST and nobody can sign in. Relax the guard to check `Sec-Fetch-Site` only when present with `Origin` always, or refuse such a `PANEL_ORIGIN` at start? | the owner | not blocking; the quick start uses localhost | `sameOriginRequest`, or `parseConfig` in `panel/lib/config.ts` |
| Q-09 | The panel's proxy treats any path whose last segment holds a dot as a file, so `/en/users/a.b` renders the 404 page without the CSP or locale routing. | the owner | not blocking | list the panel's real public files, as the public site does |

## Closed

| ID | Question | Decision | Date | Recorded in |
|---|---|---|---|---|
| Q-10 | Send HSTS with `preload`? | No: `max-age=31536000; includeSubDomains` only, until a project submits its domain to the preload list | 2026-12-06 | [Security rules](./rules/security.md) R-SECURITY-10 and §4 |
| Q-11 | How does the panel learn the client address behind its proxies? | `TRUSTED_PROXY_HOPS`, read from the right like the API; the panel sends the API one fresh `X-Forwarded-For`; production refuses zero hops | 2026-12-06 | [Security rules](./rules/security.md) R-SECURITY-04, R-SECURITY-05 |
| Q-12 | Render the public site statically, or send a nonce CSP? | A nonce CSP, so every page is rendered per request | 2026-12-06 | [0001 v2 stack](../architecture/0001-v2-stack.md) |
| Q-13 | How does `GET /v1/users` page? | Keyset by id: `?after=&limit=`, answered as `{items, pagination: {next_cursor}}` | 2026-12-06 | [Users](./modules/users.md) |
