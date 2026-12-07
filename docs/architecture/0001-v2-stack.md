---
title: 0001 The v2 stack
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
lang: en
export: pdf
export_toc: true
---

# 0001 The v2 stack

> Why v2 is a rewrite, and why it is a Go API with sqlx, two Next.js apps, a cookie session held by the panel and a nonce CSP on every page.

## Context

v1 (tag `v1.5.1`, still reachable) had a Go API, an Angular panel and a Go web site
rendered with templ. Its sign-in and registration returned a fixed success, and the web
site kept each request's token in a process-wide variable, so one visitor's token could
serve another visitor's request. The base a project needs first, staff sessions, was the
part that did not work, and it carried names and integrations of earlier products.

The decisions below were made between 2026-12-05 and 2026-12-07, with Go 1.27, Next.js
16.5 and PostgreSQL 19 current.

## Decisions

### A rewrite, released as v2.0.0

Nothing from v1 is carried over as code. The v1 tag stays, so a project built on it can
still read it.

| Rejected | Why |
|---|---|
| Upgrade v1 in place | The parts to keep were the parts to replace: sessions, the token handling, the panel. An upgrade would have kept their shape. |

### Go API with chi and sqlx

The API is Go, standard library first, chi for routing, sqlx over the pgx driver, and
grantz for roles and permissions. Its packages follow `cmd/` plus `internal/`.

| Rejected | Why |
|---|---|
| GORM | The schema is small, and its correctness rests on hand-written SQL: conditional updates that claim a token once, `FOR SHARE` and `FOR UPDATE` row locks that order a sign-in against a password change. An ORM would add weight and hide the statements that carry those guarantees. A project that grows to many tables moves to GORM in its own design step, inside `repository/`. |
| A hand-rolled role table | grantz already resolves permission keys from roles, with a superuser hook, and is tested on its own. |
| Redis for rate limits now | The limiter is an interface with an in-memory store; a shared store is added when a project runs more than one API instance ([open questions](../project/open-questions.md) Q-01). |

### Next.js for the panel and the public site

Both front ends are Next.js with TypeScript and next-intl, English and Turkish. The owner
decided this on 2026-12-05: Next.js is the default for new panels and sites, so one stack
serves both.

| Rejected | Why |
|---|---|
| Keep Angular for the panel | Not the default stack. A browser-only app also has no server of its own, so the tokens would sit where page scripts can read them. |
| Keep templ for the site | Not the default stack, and a second front-end stack for one team. |

### The panel holds the session in cookies

The API is a bearer-token API: it never sets or reads a cookie, so a mobile client can use
it later. The panel is the browser's only way to the API. It keeps the access and refresh
tokens in httpOnly, SameSite=Lax cookies, the refresh cookie only on `/api/auth/session`,
and forwards calls through `/api/proxy` with the token as a bearer header.

| Rejected | Why |
|---|---|
| Tokens in `localStorage` | Any script on the page, injected or from a dependency, could read and send them. |
| The browser calls the API with API-set cookies | The API would need CORS with credentials and its own cross-site request defence, and the mobile client would need a second scheme. |

### A nonce CSP, so every page renders per request

Both apps send a Content-Security-Policy with a fresh nonce per request and allow no
`unsafe-inline` script in production. Next.js can only stamp a nonce while it renders, so
every page renders per request (`await connection()` in the layouts).

| Rejected | Why |
|---|---|
| Static pages with `unsafe-inline` | A static Next.js 16.5 page carries inline bootstrap scripts; allowing them all gives up most of what a CSP is for. |
| Static pages with subresource integrity | It covers script files, not those inline scripts. |

The cost is that HTML is not served from a static cache. The gain beyond the CSP: `SITE_URL`
and `APP_ENV` are read at start, so one image serves every environment.

### Mail through SMTP only

One mail implementation, the standard library's SMTP client behind a `Mailer` interface;
Mailpit stands in locally and tests use an in-memory fake.

| Rejected | Why |
|---|---|
| A sender that writes mail to the log in development | The log would hold working set-password tokens. |
| gomail v1.3.2 | It always authenticates, which fails against Mailpit and IP-authorized relays, and one message object is not safe to share between the mail workers. A project that needs templates or attachments adds an adapter behind `Mailer`. |

## Consequences

- The handbook in [docs/project](../project/README.md) describes the system these
  decisions produced; this record is why it has that shape.
- Every page of both apps costs a render per request.
- A second API instance needs the shared rate-limit store first.
