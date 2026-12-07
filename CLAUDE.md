# Starter Kit

A starting point for a product that needs a Go API, a staff panel and a public website.
Staff are invited by email, sign in with a password, and work within the permissions of
their roles; the panel holds their session in httpOnly cookies and is the API's only
client; the public site is separate and never calls the API. A project copies the kit,
renames it and builds its own features on it. It must never weaken the session, permission
or rate-limit guarantees in [the security rules](docs/project/rules/security.md), and never
ship a secret value in a file.

The global rules (`~/.claude/CLAUDE.md`) apply on top of this file; a conflict goes to the
owner, and the global rule holds until then (global CLAUDE.md §8). This file follows the
project kit (`~/.claude/project-kit/`); its version is in `.claude/project-kit`. Those paths
are the maintainer's user-level configuration, which this repository does not ship.

## Where things are

- The handbook: [docs/README.md](docs/README.md), by the documentation standard.
- The agent index: [.claude/AGENT_REGISTRY.md](.claude/AGENT_REGISTRY.md), the layer guides,
  topic rules and subagents.
- Layers: `api/` (Go), `panel/` (Next.js), `web/` (Next.js). The SQL lives at the root:
  `migrations/` and the generated `struct.sql`; the database scripts are in `scripts/`.

## The handbook is the rule book

`docs/project/` says what this project is and what must stay true; read it before code.
Before planning a change, read `charter.md` for scope, the `modules/` file the change
falls in, the `rules/` and `flows/` files it touches and `glossary.md` for the names, then
answer [change-gate.md](docs/project/change-gate.md). Where the handbook and memory or a
comment disagree, the handbook holds until the owner decides, and the disagreement is
reported. A change that alters a module, rule set or flow updates its file in the same
change, and `make docs-check` runs before the commit message.

## Invariants

- Every API route outside `PublicRoutes` needs a valid access token, and every staff route a
  catalogue permission; the walks in `api/internal/router/router_test.go` fail a new route
  that fits no list (R-SECURITY-01, R-SECURITY-02).
- No token ever reaches browser JavaScript: the panel keeps both in httpOnly cookies
  (R-SECURITY-06).
- A refresh token is claimed once, under the account's row lock, and a rotation never moves
  a session past its absolute expiry (M-AUTH-03, M-AUTH-05).
- A password change, a reset, a disable and a role change end every session of the account
  and move its token floor in the same transaction (M-AUTH-11, M-USERS-04).
- A caller who is not a superuser never changes a superuser, an account wider than itself,
  or its own status and roles (M-USERS-01, M-USERS-02, M-USERS-03).
- The client address is read from the trusted hops only, in the API and the panel alike
  (R-SECURITY-04, R-SECURITY-05).
- The API connects as `starter_app`, which cannot change the schema; migrations run as
  `starter_writer` (R-SECURITY-20).
- `struct.sql` is generated from `migrations/` by `make schema`, never edited by hand;
  `make schema-check` fails when they differ.
- `api/.coverage-floor` only rises.

## Commands

- Check before every commit: `make check` (the three apps' gates). Per app:
  `make -C api check` (lint, a throwaway Postgres, unit and integration tests with `-race`,
  coverage floor), `make -C panel check`, `make -C web check`.
- Schema: `make schema` after a new migration; `make schema-check`; `make migrate-test`.
- Local stack: copy `.env.example` to `.env`, fill each secret with `openssl rand -hex 32`,
  then `docker compose up --build`. The first superuser:
  `docker compose run --rm api invite-admin -email E -name N`; the link arrives in Mailpit at
  `http://localhost:8025`.
- Compose model test: `make compose-test`. Docs: `make docs-check` at the end of a task
  that changed `docs/` or code a document covers.
- Migrations against a real database: `scripts/migrate.sh --host H --port P --dbname D`, a
  dry run until `--apply`, as `starter_writer` with the password in the environment.

## Status

v2 is built on the `v2` branch and is headed for the `v2.0.0` release; open decisions are in
[open questions](docs/project/open-questions.md).
