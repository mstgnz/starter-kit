---
title: Data model
audience: internal
status: active
owner: mstgnz
updated: 2026-12-07
verified_at: 2026-12-07
covers: struct.sql migrations scripts/db-roles.sql
lang: en
export: pdf
export_toc: true
---

# Data model

> Why the database is the way it is. `struct.sql` says what it is; this file holds what
> cannot be read from there.

<!--
  This file does NOT repeat the schema. Only what pg_dump cannot carry goes here: the reason.
-->

## 1. Source files

| File | What | How it is produced |
|---|---|---|
| `struct.sql` | The whole structure: tables, indexes, constraints, foreign keys. No rows. | `make schema`: applies `migrations/` to a throwaway Postgres as the production roles, then runs `scripts/schema-dump.sh` |
| `migrations/` | Schema changes, one dated file each, at the repository root. Applied in name order by `scripts/migrate.sh`. | written by hand |
| `scripts/db-roles.sql` | The three login roles and their grants. | written by hand, run once per database |

**`struct.sql` is never edited by hand.** A schema change is a new file under `migrations/`;
`make schema` regenerates the snapshot in the same commit, and CI runs `make schema-check`
to fail a snapshot that does not match the migrations.

There is no `lookup.sql`: `scripts/lookup-tables.txt` lists no table, because the kit has no
definition table whose rows belong in the repository (§3).

## 2. Entity map

`system_logs` stands alone and is left out: it has no foreign key, on purpose (§4).

```mermaid
erDiagram
    USERS ||--o{ REFRESH_TOKENS : "signs in as"
    USERS ||--o{ ACTION_TOKENS : "is mailed"
    USERS ||--o{ GRANTZ_USER_ROLES : "holds"
    GRANTZ_ROLES ||--o{ GRANTZ_USER_ROLES : "given as"
    GRANTZ_ROLES ||--o{ GRANTZ_ROLE_PERMISSIONS : "grants"
    GRANTZ_PERMISSIONS ||--o{ GRANTZ_ROLE_PERMISSIONS : "granted by"
    USERS ||--o{ GRANTZ_USER_PERMISSIONS : "has exception"
    GRANTZ_PERMISSIONS ||--o{ GRANTZ_USER_PERMISSIONS : "excepted in"
```

## 3. Definition tables

| Table | Defines | Value hard-coded in the code |
|---|---|---|
| `grantz_permissions` | the permission keys | every key, in `api/internal/service/catalogue.go` `Catalogue`. The API writes the table from the code at each boot, so the code is the source and the table follows. |
| `grantz_roles`, `grantz_role_permissions` | roles and what they grant | `admin` and `viewer`, seeded once from `DefaultRoles`. No code path branches on a role key. |

Neither is in `scripts/lookup-tables.txt`. The catalogue is written by the API, and roles are
per-installation state that a project edits; committing their rows would hand one
installation's roles to the next.

Account status and token purpose are `CHECK` lists rather than tables: the code branches on
every value, so they are code-level invariants (`rules/database.md` §4).

## 4. Constraints with a reason

| Object | Kind | Why it exists |
|---|---|---|
| `users.id` `uuid DEFAULT uuidv7()` | primary key | The id appears in panel URLs, so it is a uuid; v7 is time-ordered, which keeps inserts local in the index and makes the keyset list (`ORDER BY id`) follow creation order. |
| `users.email` UNIQUE, `CHECK (email = lower(email))` | unique, check | One account per mailbox. The check refuses a write path that forgot to normalise, which the UNIQUE alone would let through as a second account. |
| `users.name` `CHECK (char_length BETWEEN 1 AND 200)` | check | The same bound as `validate.Name`, so the database refuses what the API would. |
| `users.status` `CHECK IN ('invited', 'active', 'disabled')` | check | A code-level set: the service branches on each value. |
| `users_active_has_password` | check | An active account always has a password. The invite completion sets both in one statement; this stops any other path from activating a passwordless account. |
| `users.tokens_valid_after` `NOT NULL DEFAULT now()` | column default | The token floor. Every access token is compared with it; a password change, a reset, a disable or a role change moves it, stamped with `clock_timestamp()` after the row lock. |
| `users.password_hash`, `users.email_verified_at` nullable | nullable on purpose | NULL while the account is invited, until its link is used. |
| `refresh_tokens.token_hash` UNIQUE, `CHECK (octet_length = 32)` | unique, check | The token is looked up by its hash. 32 bytes is a SHA-256; a raw token stored by mistake fails the check. |
| `refresh_tokens_expiry_order` | check | Idle expiry never outlives the absolute expiry. |
| `refresh_tokens.used_at`, `revoked_at` nullable | nullable on purpose | NULL until rotation, NULL until revoke. The rotation claim is one `UPDATE ... WHERE used_at IS NULL AND revoked_at IS NULL`: the NULLs are the claimable state. |
| `refresh_tokens_user_idx` | index | Serves the foreign key and "revoke every family of a user". |
| `refresh_tokens_family_idx` | index | Serves "revoke one family". |
| `refresh_tokens_absolute_expires_idx` | index | Serves the scheduler's delete of rows a day past their family's absolute expiry. |
| `action_tokens_live_idx` | partial unique index on `(user_id, purpose) WHERE used_at IS NULL` | At most one live link per account and purpose. Two concurrent issues both supersede and insert; the loser fails here with 23505, mapped to `ErrDuplicate` and answered 409 "an invitation is being sent". This index is the guard, not a read before the write. |
| `action_tokens_ttl` | check `expires_at <= created_at + 1 hour` | No link lives longer than an hour, whatever the code passes. |
| `action_tokens.purpose` `CHECK IN ('invite', 'reset')` | check | A code-level set. |
| `action_tokens_user_idx` | index | Serves the foreign key. |
| every `user_id` foreign key | `ON DELETE CASCADE` | A token, a role assignment or an exception means nothing without its account. No route deletes accounts; the cascade only acts on a delete made by hand. |
| `grantz_*` tables | as grantz v0.5.0 publishes them | Copied from `migrations/001_init_postgres_uuid.sql` of `github.com/mstgnz/grantz`, plus the foreign key from each `user_id` to `users`, which grantz leaves to the host because it does not own the accounts. |
| `grantz_roles.id` `integer GENERATED BY DEFAULT` | identity | As grantz publishes it, so a seed can fix role ids. It differs from the kit's own `bigint GENERATED ALWAYS` on purpose. |
| `grantz_*_permission_idx`, `grantz_user_roles_role_idx` | indexes | Serve the cascades from `grantz_permissions` and `grantz_roles`, and "who holds this role or permission". |
| `system_logs`, no foreign key | design choice | A log line outlives the rows it mentions; the ids it needs are in `attrs`. |
| `system_logs.level` `CHECK IN ('warn', 'error', 'security')` | check | Info lines go to stdout and are never kept. |
| `system_logs_created_idx` | index | Serves the retention delete and "latest entries". |

### Roles and grants

`scripts/db-roles.sql` creates three login roles (`rules/database.md` §12):

| Role | Can | Used by |
|---|---|---|
| `starter_writer` | owns the schema, runs migrations | the owner, by hand |
| `starter_app` | `SELECT`, `INSERT`, `UPDATE`, `DELETE` on tables; `USAGE` and `SELECT` on sequences; no DDL | the API |
| `starter_reader` | read only, `default_transaction_read_only` | local tooling |

The API's connections set a statement timeout, an idle-in-transaction timeout and a lock
timeout (`DB_STATEMENT_TIMEOUT` 30 s, `DB_IDLE_IN_TX_TIMEOUT` 60 s, `DB_LOCK_TIMEOUT` 5 s by
default), so a stuck query cannot hold rows. In production the API refuses to boot when its
role can create objects in `public` (`Store.CanCreateInPublic`; the app role is checked
against a real database by `TestAppRole_CannotChangeTheSchema`).

## 5. Ownership

Which module writes which table lives in [integration](./integration.md), in one place.

## 6. Known debt

| What | Why it is a problem | Cost to fix |
|---|---|---|
| Used refresh tokens stay until a day past their family's absolute expiry. | An account in daily use adds about one row per 15 minutes of activity, up to 90 days. Deleting them sooner would turn a late replay into "unknown token", which revokes nothing. | Low: watch the table size; a narrower cleanup needs a decision on reuse detection first. |
| `system_logs` has an index on `created_at` only. | A search by `event` or `level` reads every row in the retention window. | Low: add the index with the first screen or query that needs it. |
