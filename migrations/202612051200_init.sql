-- 202612051200_init.sql: the starter schema. Staff accounts, refresh token families,
-- invite and reset tokens, kept logs, and the grantz authorization tables.
--
-- Target: a new, empty database. Run as <db>_writer, the schema owner, by
-- scripts/migrate.sh. It carries no role names and no grants: those are in
-- scripts/db-roles.sql. Why each constraint and index exists: docs/project/data-model.md.
--
-- Undo (an empty database only): DROP TABLE grantz_user_permissions, grantz_user_roles,
-- grantz_role_permissions, grantz_roles, grantz_permissions, system_logs, action_tokens,
-- refresh_tokens, users;

-- Staff accounts. The id is exposed in URLs, so it is a time-ordered uuid.
CREATE TABLE users (
    id                 uuid        PRIMARY KEY DEFAULT uuidv7(),
    email              text        NOT NULL UNIQUE CHECK (email = lower(email)),
    name               text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    -- NULL while the user is invited and has not set a password yet.
    password_hash      text,
    status             text        NOT NULL DEFAULT 'invited'
                                   CHECK (status IN ('invited', 'active', 'disabled')),
    is_superuser       boolean     NOT NULL DEFAULT false,
    -- NULL until the user follows an emailed set-password link.
    email_verified_at  timestamptz,
    -- Access tokens issued at or before this moment are rejected.
    tokens_valid_after timestamptz NOT NULL DEFAULT now(),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_active_has_password CHECK (status <> 'active' OR password_hash IS NOT NULL)
);

-- One row per refresh token; a family is one login's rotation chain.
CREATE TABLE refresh_tokens (
    id                  bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id             uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    family_id           uuid        NOT NULL,
    token_hash          bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    expires_at          timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    -- NULL until the token is rotated.
    used_at             timestamptz,
    -- NULL until the family is revoked.
    revoked_at          timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT refresh_tokens_expiry_order CHECK (expires_at <= absolute_expires_at)
);

-- Serves the FK and "revoke every family of a user".
CREATE INDEX refresh_tokens_user_idx ON refresh_tokens (user_id);
-- Serves "revoke one family".
CREATE INDEX refresh_tokens_family_idx ON refresh_tokens (family_id);
-- Serves the scheduler's delete of families past their absolute expiry.
CREATE INDEX refresh_tokens_absolute_expires_idx ON refresh_tokens (absolute_expires_at);

-- Single-use emailed tokens: invite and password reset.
CREATE TABLE action_tokens (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    text        NOT NULL CHECK (purpose IN ('invite', 'reset')),
    token_hash bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    expires_at timestamptz NOT NULL,
    -- NULL while the token is live; set when it is used or superseded.
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT action_tokens_ttl CHECK (expires_at <= created_at + interval '1 hour')
);

-- Serves the FK.
CREATE INDEX action_tokens_user_idx ON action_tokens (user_id);
-- At most one live token per user and purpose; a lost issue race fails here.
CREATE UNIQUE INDEX action_tokens_live_idx ON action_tokens (user_id, purpose) WHERE used_at IS NULL;

-- Warnings, errors and security events kept for the retention period.
CREATE TABLE system_logs (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    level      text        NOT NULL CHECK (level IN ('warn', 'error', 'security')),
    event      text        NOT NULL,
    message    text        NOT NULL,
    -- NULL for background work, which has no request.
    request_id text,
    -- Per-event context; its keys differ by event.
    attrs      jsonb,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Serves the retention delete and "latest entries".
CREATE INDEX system_logs_created_idx ON system_logs (created_at);

-- grantz v0.5.0 (github.com/mstgnz/grantz, migrations/001_init_postgres_uuid.sql): the
-- five tables as published, plus a foreign key from each user_id to users. The kit does
-- not own users, so it leaves that key to the host application.

CREATE TABLE grantz_permissions (
    key         text        PRIMARY KEY,
    resource    text        NOT NULL,
    action      text        NOT NULL,
    description text,
    has_fields  boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- BY DEFAULT, as grantz publishes it, so a seed can fix role ids.
CREATE TABLE grantz_roles (
    id          integer     GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,
    key         text        NOT NULL UNIQUE,
    name        text        NOT NULL,
    description text,
    active      boolean     NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz
);

CREATE TABLE grantz_role_permissions (
    role_id        integer     NOT NULL REFERENCES grantz_roles (id) ON DELETE CASCADE,
    permission_key text        NOT NULL REFERENCES grantz_permissions (key) ON DELETE CASCADE,
    fields         jsonb,
    conditions     jsonb,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (role_id, permission_key)
);

-- Serves the cascade from grantz_permissions and "which roles hold this permission".
CREATE INDEX grantz_role_permissions_permission_idx ON grantz_role_permissions (permission_key);

-- The primary key leads with user_id, so it serves the users foreign key.
CREATE TABLE grantz_user_roles (
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role_id    integer     NOT NULL REFERENCES grantz_roles (id) ON DELETE CASCADE,
    scope      jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);

-- Serves the cascade from grantz_roles and "who holds this role".
CREATE INDEX grantz_user_roles_role_idx ON grantz_user_roles (role_id);

-- The primary key leads with user_id, so it serves the users foreign key.
CREATE TABLE grantz_user_permissions (
    user_id        uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    permission_key text        NOT NULL REFERENCES grantz_permissions (key) ON DELETE CASCADE,
    effect         text        NOT NULL CHECK (effect IN ('allow', 'deny')),
    fields         jsonb,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, permission_key)
);

-- Serves the cascade from grantz_permissions and "who has an exception for this
-- permission".
CREATE INDEX grantz_user_permissions_permission_idx ON grantz_user_permissions (permission_key);
