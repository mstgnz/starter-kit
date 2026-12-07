---
paths:
  - "api/**/*"
---

# API layer guide

Go backend guide, copied from the project kit (`~/.claude/project-kit/templates/`). The
project extends it below with its own routes, integrations and domain, says which layout an
existing project keeps, and sets `paths:` above to where its API lives.

The binding rules behind this guide: [`rules/go.md`](~/.claude/rules/go.md) (layout, dependencies, idioms, tests), [`rules/solid.md`](~/.claude/rules/solid.md), [`rules/concurrency.md`](~/.claude/rules/concurrency.md), [`rules/database.md`](~/.claude/rules/database.md), [`rules/security.md`](~/.claude/rules/security.md), [`rules/deploy.md`](~/.claude/rules/deploy.md). Read `go.md` and `deploy.md` before bootstrapping.

## Stack

- Go, latest stable release (`rules/go.md` §3)
- Chi (HTTP router)
- GORM for many tables and relations, sqlx for a small service or hand-written SQL; decided in Phase 1
- pgx (Postgres driver)
- PostgreSQL (DB)
- JWT (auth); `github.com/mstgnz/grantz` for roles and permissions when the project has them
- `log/slog` (structured logs)

External libs added per-project as needed: Stripe, Twilio, VAPI, Resend, Expo Push. Pin versions in `go.mod`. Never auto-upgrade SDKs that wire to dated external API versions (Stripe API version, VAPI). Bump SDK and external account version in lockstep.

## Directory

Follows `go.dev/doc/modules/layout`: commands in `cmd/`, everything else in `internal/`, no `pkg/`.

```
api/
├── cmd/api/main.go          # Entry point: config, connections, DI wiring, server, graceful shutdown
├── internal/
│   ├── config/              # Typed env config, validated at boot
│   ├── domain/              # Entities, value types, errors that cross layers (ErrNotFound, ErrDuplicate)
│   ├── repository/          # GORM or sqlx implementations; the ORM never leaves this package
│   ├── service/             # Business logic, sentinel errors, the interfaces it consumes
│   ├── handler/             # HTTP handlers + handleXxxError
│   ├── middleware/          # JWT, API key, CORS, rate limit, request id, panic logger
│   ├── router/              # Route definitions (chi), /healthz and /readyz
│   ├── scheduler/           # Cron jobs (if needed)
│   └── platform/            # Self-contained helpers, no layer imports
│       ├── response/        # Unified JSON envelope
│       ├── validator/       # Input validation
│       ├── cache/           # Cache.Store interface (Memory / Redis)
│       └── worker/          # Bounded worker pool
├── migrations/              # Dated SQL files (rules/database.md §8)
├── Dockerfile               # rules/deploy.md §2
├── Makefile                 # rules/deploy.md §1
├── .golangci.yml
├── .coverage-floor
├── go.mod
└── go.sum
```

`struct.sql` sits at the repository root (`rules/database.md` §0).

Existing projects keep their layout until the owner revises them: `cmd/ internal/ pkg/` with interfaces in `domain/`, or the older flat `handler/ repo/ service/ infra/`. Never migrate one as a side effect, and never mix two layouts in one project.

## Dependency Flow

```
handler → service → domain (types, cross-layer errors)
             ↑
   repository (satisfies the interfaces service declares)
```

Rules:

- `domain/` has no external dependencies.
- `repository/` depends on `domain` only. GORM or sqlx stays inside it; driver errors become `domain` sentinels here.
- `service/` declares the narrow interfaces it consumes and defines business sentinel errors.
- `handler/` depends on `service`. Maps errors to HTTP via `handleXxxError`.
- `platform/` is self-contained. It imports no layer package.
- `cmd/api/main.go` wires everything via explicit constructor injection. No singletons, no service locator, no IoC container (`rules/go.md` §3).

## Response Envelope (Recommended)

```json
{
  "success": true,
  "code": 200,
  "lang_code": "OK",
  "message": "...",
  "data": { ... }
}
```

`lang_code` lets the frontend localize via dictionary lookup. `message` is fallback English.

Helpers in `internal/platform/response` (`pkg/response` in existing projects):

- `Success(w, status, data, message...)` — success
- `ErrorWithCode(w, status, langCode, message, data)` — user-facing error, use this for anything visible
- `Error(w, status, message)` — internal-only error (no lang_code)
- `ValidationError(w, fieldErrors)` — 422
- `Paginated(w, status, items, total, offset, limit)` — paginated list
- `ReadJSON(r, &dst)` — body decode with 1MB limit. Never call `json.NewDecoder` directly.

## Error Handling Pattern

1. Service returns sentinel error (`ErrUserNotFound`).
2. Handler runs `handleXxxError(w, err)` which maps to (HTTP status, lang_code, English message).
3. Frontend looks up `apiErrors.<lang_code>` for the localized string.

When adding a new endpoint:

1. Define sentinel error(s) in service.
2. Add a case to `handleXxxError` in the handler.
3. Return `response.ErrorWithCode(w, status, "ERROR_CODE", "English message", nil)`.
4. Add `apiErrors.ERROR_CODE` to every frontend i18n dictionary (web `messages/`, mobile `lib/i18n/`).

## Auth Standard

- JWT access (15 min, user ID in `sub`) + opaque refresh token rotated on every use, SHA-256
  hash stored in DB. Lifetimes, atomic rotation, reuse detection, client refresh timing and
  revocation: [`rules/security-auth.md`](~/.claude/rules/security-auth.md) "Access and refresh tokens".
- OTP (6-digit, bcrypt hash, 5 min TTL).
- Constant-time compare for webhook signatures (`subtle.ConstantTimeCompare`).
- API key auth for B2B routes (`X-API-Key` header, per-key rate limiting).

## Database

**The design bar is `~/.claude/rules/database.md`** and it is binding for any schema
change: normalization, keys, explicit `ON DELETE` on every FK, an index on every
referencing column, `numeric` money, `timestamptz` time, partial UNIQUE for external ids,
and the reversibility question before a migration runs.

- PostgreSQL, through pgx; GORM or sqlx as decided in Phase 1 (`rules/go.md` §3).
- Schema lives in `struct.sql` at project root. Hand-written and authoritative.
- Models (GORM or sqlx structs) reference the schema. Never auto-generate schema from models.
- Connection pool: `DB_MAX_OPEN_CONNS` (default 10), `DB_MAX_IDLE_CONNS` (default 5),
  `ConnMaxLifetime` 60m, `ConnMaxIdleTime` 5m, tunable via env (global rule, 2026-12-05).
  The sum of `pool × PEAK instance count` over every service on the same database server stays
  under its `max_connections` with a reserve; peak, not max-instances, because revisions
  overlap during a deploy. Too small costs latency, over the limit is a hard error for every
  app on that server: err small.
- Session timeouts go in the DSN as startup parameters, code defaults overridable by env:
  `statement_timeout` 30s, `idle_in_transaction_session_timeout` 60s, `lock_timeout` 5s. A
  pool cap cannot take back a connection an abandoned transaction holds; these can. The boot
  log prints the pool and the timeouts the process actually opened.
- Use composite partial indexes for hot queries.
- Schema changes: `struct.sql` first, then `domain` → `repository` → `service` → `handler`.

## Scheduler / Cron

- Bounded parallelism (max 20 concurrent triggers).
- Production only (`APP_ENV=production`) unless explicitly testing.
- Each cron logs start, end, and counts (processed, failed).

## Cache and Workers

- `cache.Store` interface, `Memory` and `Redis` implementations. 5 min TTL default.
- `platform/worker.Pool` (`pkg/worker` in existing projects) for webhook post-processing. Bounded queue (concurrency × 10), drop-on-full with log.

## Build and Verify

After every API change: `make check` (format, vet, lint, unit with `-race`, integration, coverage floor; `rules/deploy.md` §1). In a project without that target yet:

- `go build ./...`
- `go vet ./...`
- `go test -race ./...`, plus the project's integration suite

## Testing

[`rules/go.md`](~/.claude/rules/go.md) §8 is the rule. In short:

- Unit AND integration; 85% floor over every package under `internal/`, both profiles merged, recorded in `.coverage-floor` and never lowered.
- Service: fakes that keep real state, real business logic.
- Repository: integration tests against a real Postgres in Docker, never ORM or SQL mocks.
- Handler: `httptest`, focused on error mapping and contract.
- A bug fix starts with a test that fails before the fix.
- AI-written tests are reviewed line by line. Reject trivial assertions.

## Ship

A Docker image built by CI; production waits for `make check` and the image build on the same commit. [`rules/deploy.md`](~/.claude/rules/deploy.md).

## Project-Specific Extensions

The project's own integrations (VAPI, Twilio, Stripe, Vercel and the like), routes and domain
go in sections below this line, or in a topic file `.claude/rules/<topic>.md` listed in the
registry. A kit upgrade compares the sections above with the kit's template.

## This project

What the starter kit's API does is in the handbook: [modules](../../docs/project/modules/README.md),
[flows](../../docs/project/flows/README.md), [security rules](../../docs/project/rules/security.md).
This section says how it is built where it differs from the kit text above.

### Layout as built

- `cmd/api/main.go` has two commands: `serve` (the default) and
  `invite-admin -email E -name N`, which creates a superuser and mails its link.
- `internal/platform/`: `accesstoken`, `clientip`, `logger`, `mail`, `ratelimit`,
  `response`, `security`, `validate`, `worker`. There is no `cache/`, no API key auth, no
  OTP and no CORS: only the panel's server calls the API.
- `internal/scheduler/` runs the hourly cleanup, in production only.
- `migrations/` and `struct.sql` sit at the repository root, not under `api/`.

### Data access: sqlx

- sqlx over `pgx/v5/stdlib`, chosen for a small schema whose guarantees live in hand-written
  SQL ([0001](../../docs/architecture/0001-v2-stack.md)). A transaction goes through the
  store's `inTx`, which rolls back on an error and on a panic; no call site begins one itself.
- The concurrency guards are SQL: a conditional `UPDATE` claims a token once; the account row
  is locked `FOR SHARE` to issue and `FOR UPDATE` to move the floor or revoke, and the clock
  is read after the lock. Before touching a writer of `users`, `refresh_tokens` or
  `action_tokens`, read [the data model](../../docs/project/data-model.md) and every other
  writer of the same column.

### Roles and migrations

- Three login roles: `starter_writer` owns the schema and runs migrations, `starter_app` is the
  API (rows and sequences only, no DDL), `starter_reader` is for tools. Grants live in
  `scripts/db-roles.sql`, never in a migration. In production the API refuses to start when
  its role can create objects in `public`.
- A new migration is one dated file in `migrations/` with its undo SQL in the header, run by
  `scripts/migrate.sh` (a dry run until `--apply`); a file whose first line is
  `-- migrate: no-transaction` runs outside a transaction, for `CREATE INDEX CONCURRENTLY`.
  `make schema` regenerates `struct.sql` in the same commit; `make schema-check` and
  `make migrate-test` run in CI. Running a migration against a real database is the owner's.

### Response helpers as built

These replace the kit list above: `Success(w, status, data)`, `ErrorWithCode`,
`ValidationError`, `Unauthorized`, `Forbidden`, `Internal(w, requestID)`,
`TooManyRequests(w, retryAfter)`, `ReadJSON(w, r, &dst)` (1 MiB, unknown fields refused) and
`BadBody`. There is no code-less `Error` and no `Paginated`: a list pages by keyset,
`?after=<id>&limit=1..100`, and answers `{items, pagination: {next_cursor}}`.

### Errors and language codes

A handler maps its sentinels through an `errorSpec` list and `writeError`, whose default is a
logged 500. A new sentinel goes into its list, or `TestEverySentinelIsMapped` fails. A new
language code in `internal/handler/langcodes.go` needs `apiErrors.<CODE>` in
`panel/messages/en.json` and `tr.json`, or `TestLangCodes_EveryCodeHasPanelMessages` fails.

### Routes, permissions and limits

- A new route is placed by the walks in `internal/router/router_test.go`: on `PublicRoutes`,
  on `SelfServiceRoutes`, or behind `Permissions.Require(<key>)`. A route that sends mail also
  goes on `MailRoutes` with a rate limit.
- Permission keys are constants in `internal/domain/permission.go` and listed in
  `internal/service/catalogue.go` `Catalogue`; the panel names only those keys
  (`panel/lib/panel-nav.test.ts`).
- Rate limits are `internal/service/limits.go` `RateLimits`, counted in memory per process
  ([open questions](../../docs/project/open-questions.md) Q-01).
- Mail runs on the worker pool: 4 workers, a queue of 256, 45 s per task
  (`cmd/api/main.go`); a full queue drops the task with a kept warning.
