---
title: Charter
audience: internal
status: draft
owner: mstgnz
updated: 2026-12-07
lang: en
export: pdf
export_toc: true
---

# Charter

> A starting point for a product that needs a Go API, a staff panel with invite-only accounts and roles, and a public website, built so that a project renames it and starts on its own features the same day.

## 0. System at a glance

```mermaid
flowchart LR
    ST["Staff"] -->|"sign in, manage accounts and roles"| P["Panel (Next.js)"]
    V["Site visitor"] -->|"reads pages"| W["Public site (Next.js)"]
    R["Invite or reset recipient"] -->|"sets a password through a link"| P
    OP["Operator"] -->|"creates the first superuser"| A["API (Go)"]
    P -->|"JSON over HTTP, tokens from cookies"| A
    A -->|"accounts, sessions, roles, kept logs"| DB["PostgreSQL"]
    A -->|"invite and reset mail"| M["SMTP server"]
    M -.->|"link"| R
```

Staff work in the panel, which holds their session in httpOnly cookies and is the only
client of the API. The API owns every account, session and role in PostgreSQL and sends
invite and reset mail through SMTP. The public site is separate: it serves pages and never
calls the API.

Main flows: [Flows](./flows/README.md). Modules: [Modules](./modules/README.md).

## 1. Problem

Every new product needs the same base before its first feature: staff who sign in, sessions
that renew and end correctly, invitations, password resets, roles, security headers, rate
limits, migrations, tests and CI. Built in a hurry at the start of each project, this base is
where the security bugs hide, and each project fixes them again on its own. A team that
starts from a base already built and tested spends its first week on the product instead.

## 2. Scope: what the project does

- Staff sign in with an email address and a password.
- A session renews itself while in use and ends on sign-out, a password change, a reset, a role change or a disable.
- Staff with the invite permission invite others by email; the invitee sets a password through a link valid one hour.
- Anyone can ask for a reset link; only an active account receives one, and the answer never says which.
- A staff member changes their own password.
- Staff with the right permissions list, view, rename, disable and re-enable accounts, and replace an account's roles.
- A role is a set of permissions from a fixed catalogue; two roles, admin and viewer, are seeded.
- An operator creates a superuser from the command line.
- The panel and the public site serve English and Turkish.
- The public site serves localized pages with canonical and alternate links, a sitemap, robots.txt and share cards; only production is indexable.
- The whole stack runs locally with one compose command, and CI checks each app on every push.

## 3. Out of scope: what the project does not do

| Not done | Why |
|---|---|
| End-user or customer accounts, self sign-up, social sign-in | They differ per product: sign-up rules, verification and account linking are the product's decisions. The kit has staff only. |
| Deleting an account | Disable keeps the account and its kept logs together; a delete needs a decision about the logs that name the account. |
| A second factor (MFA) | Not in v2.0. It is the first addition for a project that handles sensitive data. |
| Editing roles or permissions from the panel | Roles change in the database; the catalogue lives in code, so a permission cannot exist without the code that checks it. |
| Rate limits shared across several API instances | Counted per process in v2.0; a shared store is the next step ([open questions](./open-questions.md) Q-01). |
| A deploy pipeline | Each project deploys to its own host; the README says where the job goes. |
| Content management for the public site | Pages are code; a project that needs editors adds a CMS. |

## 4. Who it is for

| User type | Uses it for | How many |
|---|---|---|
| A developer starting a product | the base to rename and build on | <<...>> |
| Staff of that product | the panel | <<...>> |
| Visitors of that product | the public site | <<...>> |

Roles and permissions in detail: [Actors and roles](./actors.md).

## 5. Success measures

| Measure | Target | Today | Where it is read |
|---|---|---|---|
| Go test coverage over every package under `api/internal/` | 85% or more, never lower than the last floor | 93% floor | `api/.coverage-floor`, `make -C api check` |
| `make check` in each app and CI on `v2` | green on every commit | green | GitHub Actions |
| Time from clone to a signed-in superuser on a laptop | <<...>> | <<...>> | the README quick start |

## 6. Constraints

| Constraint | Kind | Effect |
|---|---|---|
| Kept logs hold staff IP addresses and account ids for at least 90 days (`LOG_RETENTION_DAYS`) | legal | a project under data protection law names the legal basis and the retention in its own privacy terms |
| One PostgreSQL database | technical | every guard against concurrent requests lives in it |
| Mail only through SMTP | technical | invites and resets need a working SMTP server, with TLS in production |
| The API trusts the hops in front of it | technical | the API must not be reachable except through those hops |

## 7. Ownership

| | |
|---|---|
| Product owner | the repository maintainer, the `owner` of these documents |
| Technical owner | the repository maintainer |
| Legal entity | <<company>> |
| Production | not live: a starting point, deployed by each project |

## Open

The charter-level open question is Q-01, shared rate limits; the rest are in
[open questions](./open-questions.md).
