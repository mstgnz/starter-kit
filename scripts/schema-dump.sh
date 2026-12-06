#!/usr/bin/env bash
#
# schema-dump.sh - regenerate the database snapshot from the live schema.
#
#   ./scripts/schema-dump.sh                 # dump, using the project's env file
#   ./scripts/schema-dump.sh --check         # do not connect; report staleness
#   ./scripts/schema-dump.sh --suggest       # list candidate lookup tables
#   ENV_FILE=api/.env ./scripts/schema-dump.sh
#   DATABASE_URL=postgres://... ./scripts/schema-dump.sh
#
# Writes two files, and they only make sense together:
#
#   struct.sql   The structure: every table, column, type, index, constraint,
#                foreign key, trigger, function and view. No rows.
#
#   lookup.sql   The rows of the DEFINITION tables only: `*_types`,
#                `*_statuses`, and anything else on the allowlist. Without
#                these, `status_id = 3` is unreadable in the schema, in the
#                code, and to anybody reasoning about either.
#
# They exist so that a person or an agent can answer a question about the data
# model without a database connection, and they are only worth having if they
# are current. This script is the only thing that writes them. Never hand-edit
# either file: the next dump discards whatever you wrote, silently, which is the
# failure mode every generated file has.
#
# WHEN TO RUN IT: immediately after applying a migration, in the same commit as
# the migration. The change gate in docs/project/change-gate.md has this as a
# line item for that reason.
#
# THE LOOKUP ALLOWLIST IS EXPLICIT, AND THAT IS A SAFETY RULE, NOT A
# PREFERENCE. Tables are read from scripts/lookup-tables.txt, never discovered
# by pattern at dump time. A name pattern that matches one table too many puts
# real customer rows into the repository, and a repository does not forget.
# `--suggest` proposes candidates; a person puts them on the list.
#
# WHAT NEITHER FILE CARRIES:
#   * Operational state. Per-installation configuration (feature flags somebody
#     turned on, an enforced signature, tenant rows) is not definition data. A
#     new installation must not inherit another installation's settings. That
#     belongs in a hand-maintained seed.sql, if the project needs one.
#   * Reasons. pg_dump cannot produce prose, so why a partial unique index
#     exists, why a foreign key restricts rather than cascades, and what a
#     trigger protects all live in docs/project/data-model.md.
#
# Requires: pg_dump on PATH, matching the server's major version.

set -euo pipefail

MODE="dump"
while [ $# -gt 0 ]; do
  case "$1" in
    --check)   MODE="check"; shift ;;
    --suggest) MODE="suggest"; shift ;;
    -h|--help) sed -n '2,45p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) printf 'unknown option: %s\n' "$1" >&2; exit 1 ;;
  esac
done

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${OUT:-$ROOT/struct.sql}"
LOOKUP_OUT="${LOOKUP_OUT:-$ROOT/lookup.sql}"
LOOKUP_LIST="${LOOKUP_LIST:-$(dirname "${BASH_SOURCE[0]}")/lookup-tables.txt}"
# Where the SQL lives: a root migrations/, one dated file each (1.2.0). docs/migrations/
# holds notes, but projects older than 1.2.0 kept SQL there too, so both are scanned unless
# MIGRATIONS names one.
MIGRATION_DIRS=("${MIGRATIONS:-$ROOT/migrations}")
[ -n "${MIGRATIONS:-}" ] || MIGRATION_DIRS+=("$ROOT/docs/migrations")

die()  { printf '\033[31m%s\033[0m\n' "$1" >&2; exit 1; }
note() { printf '\033[32m%s\033[0m\n' "$1"; }
warn() { printf '\033[33m%s\033[0m\n' "$1"; }

# ---------------------------------------------------------------------- check
# Cannot verify the snapshot against a database without connecting, so check the
# proxy that actually catches the mistake: a migration written or applied after
# the snapshot was last regenerated.
if [ "$MODE" = "check" ]; then
  stale=0
  [ -f "$OUT" ] || die "no $OUT. Run this script without --check."

  when() {
    if [ -d "$ROOT/.git" ]; then
      git -C "$ROOT" log -1 --format=%ct -- "$1" 2>/dev/null
    fi
    :
  }
  snap=$(when "$OUT"); [ -n "$snap" ] || snap=$(stat -f %m "$OUT" 2>/dev/null || stat -c %Y "$OUT")

  for dir in "${MIGRATION_DIRS[@]}"; do
    [ -d "$dir" ] || continue
    while IFS= read -r m; do
      [ -n "$m" ] || continue
      mt=$(when "$m"); [ -n "$mt" ] || mt=$(stat -f %m "$m" 2>/dev/null || stat -c %Y "$m")
      if [ "$mt" -gt "$snap" ]; then
        warn "$(basename "$m") is newer than struct.sql. Apply it, then rerun this script."
        stale=1
      fi
    done < <(find "$dir" -name '*.sql' 2>/dev/null | sort)
  done

  [ "$stale" -eq 1 ] && exit 1
  note "struct.sql is not behind any migration"
  exit 0
fi

# ------------------------------------------------------------------ connection
# Values are read into the environment and never echoed. A connection string in
# a terminal transcript is a leaked credential, permanently.
#
# The file is read line by line, never sourced. Two reasons. `source <(...)`
# reads nothing under the bash 3.2 that macOS ships (it sizes the pipe at zero
# bytes), which made this script die with "no database configuration" on every
# Mac until 2026-09-15. And sourcing executes the file: a value with `$(...)`
# in it would run. Here a value is taken literally, quotes and a trailing
# comment stripped, and only the listed keys are exported.
read_env_file() {
  local line key value
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in
      DATABASE_URL=*|DB_HOST=*|DB_PORT=*|DB_NAME=*|DB_USER=*|DB_PASS=*|DB_PASSWORD=*) ;;
      *) continue ;;
    esac
    key="${line%%=*}"
    value="${line#*=}"
    value="$(printf '%s' "$value" | sed -e 's/[[:space:]]#.*$//' -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
    case "$value" in
      \"*\") value="${value#\"}"; value="${value%\"}" ;;
      \'*\') value="${value#\'}"; value="${value%\'}" ;;
    esac
    export "$key=$value"
  done < "$1"
}

if [ -z "${DATABASE_URL:-}" ] && [ -z "${PGHOST:-}${DB_HOST:-}" ]; then
  for candidate in "${ENV_FILE:-}" "$ROOT/api/.env" "$ROOT/.env"; do
    [ -n "$candidate" ] && [ -f "$candidate" ] || continue
    read_env_file "$candidate"
    break
  done
fi

command -v pg_dump >/dev/null || die "pg_dump not found. brew install libpq, or postgresql"

# One place that knows how to reach the database, so no credential is assembled
# on a command line twice. Nothing here echoes a password.
CONN=()
if [ -n "${DATABASE_URL:-}" ]; then
  CONN=("$DATABASE_URL")
  TARGET="${DATABASE_URL##*@}"
else
  export PGPASSWORD="${DB_PASS:-${DB_PASSWORD:-${PGPASSWORD:-}}}"
  host="${DB_HOST:-${PGHOST:-}}"
  port="${DB_PORT:-${PGPORT:-5432}}"
  name="${DB_NAME:-${PGDATABASE:-}}"
  user="${DB_USER:-${PGUSER:-}}"
  [ -n "$host" ] && [ -n "$name" ] || die "no database configuration found. Set DATABASE_URL, or DB_HOST/DB_NAME, or point ENV_FILE at the file that has them."
  CONN=(--host="$host" --port="$port" --username="$user" --dbname="$name")
  TARGET="$host:$port/$name"
fi

# ------------------------------------------------------------------- suggest
# Proposes tables that LOOK like definition tables. It proposes; it never dumps.
# The output is meant to be read and edited down, not piped into the list.
if [ "$MODE" = "suggest" ]; then
  command -v psql >/dev/null || die "psql not found, needed for --suggest"
  note "candidate definition tables in $TARGET"
  echo
  psql "${CONN[@]}" -At -F'|' -c "
    SELECT c.relname, (SELECT reltuples::bigint FROM pg_class WHERE oid = c.oid)
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE c.relkind = 'r' AND n.nspname = 'public'
      AND (c.relname ~ '_(types?|statuses|status|situations?|states?|kinds?|categories|codes?|roles?|levels?)\$'
           OR c.relname ~ '^(ref|lookup|def)_')
    ORDER BY c.relname" \
  | while IFS='|' read -r t rows; do
      # reltuples is -1 until the table has been analysed, and "-1 rows" reads
      # like a real answer.
      [ "${rows:-0}" -lt 0 ] 2>/dev/null && rows="not analysed"
      printf '  %-40s %s\n' "$t" "$rows"
    done
  echo
  warn "read every one of these before adding it to $(basename "$LOOKUP_LIST")."
  warn "a table on that list has its rows committed to the repository, permanently."
  exit 0
fi

TMP="$(mktemp)"; trap 'rm -f "$TMP" "$TMP.clean"' EXIT

# Print the target without the credentials, so a dump of the wrong environment
# is caught before it overwrites the snapshot.
note "dumping schema of $TARGET"
pg_dump "${CONN[@]}" --schema-only --no-owner --no-privileges > "$TMP"

# --------------------------------------------------------------------- clean up
# Three kinds of line change on every single dump and change nothing about the
# schema. Left in, every regeneration produces a diff, every diff has to be read
# to find out it says nothing, and the regeneration stops being run.
#
#   \restrict / \unrestrict  psql meta-commands carrying a random token
#                            (pg_dump 17+). Not SQL: a harness that feeds this
#                            file to a driver rather than to psql fails on them.
#   Dumped from / Dumped by  server and client versions, which move with every
#                            upgrade on either side.
grep -vE '^\\(restrict|unrestrict)|^-- Dumped (from|by) ' "$TMP" > "$TMP.clean"

{
  printf '%s\n' \
    "-- ============================================================" \
    "-- Schema SNAPSHOT. GENERATED by scripts/schema-dump.sh." \
    "--" \
    "-- Do not edit by hand: the next dump discards whatever you wrote." \
    "--" \
    "-- This is what the database IS, structure only, no data. It is not a" \
    "-- migration: it carries CREATE, not ALTER, so applying it to a database" \
    "-- that already has these objects fails on the first one." \
    "--" \
    "-- A schema change is a dated file in migrations/, applied by hand, after" \
    "-- which this snapshot is regenerated in the same commit." \
    "--" \
    "-- Why the schema looks the way it does: docs/project/data-model.md" \
    "-- ============================================================" \
    ""
  cat "$TMP.clean"
} > "$OUT"
rm -f "$TMP.clean"

objects=$(grep -cE '^(CREATE|ALTER TABLE ONLY)' "$OUT" || true)
note "wrote $OUT ($(wc -l < "$OUT" | tr -d ' ') lines, $objects objects)"

# ------------------------------------------------------------------- lookup
# Definition tables only, from the explicit allowlist. Rows are sorted so the
# diff of a regeneration says what changed instead of saying that pg_dump chose
# a different physical order.
if [ ! -f "$LOOKUP_LIST" ]; then
  warn "no $LOOKUP_LIST, so no lookup.sql was written."
  warn "run --suggest to see the candidates, then create the list."
else
  # sed per line, not tr on the stream: tr would strip the newlines too and
  # weld every table name into one.
  tables=$(grep -vE '^[[:space:]]*(#|$)' "$LOOKUP_LIST" | sed 's/[[:space:]]//g' | grep -v '^$' || true)
  if [ -z "$tables" ]; then
    warn "$LOOKUP_LIST is empty, so no lookup.sql was written."
  else
    {
      printf '%s\n' \
        "-- ============================================================" \
        "-- Definition table DATA. GENERATED by scripts/schema-dump.sh." \
        "--" \
        "-- Do not edit by hand: the next dump discards whatever you wrote." \
        "--" \
        "-- These are the rows that give meaning to the *_id columns in the" \
        "-- schema and in the code. Without them, status_id = 3 is unreadable." \
        "--" \
        "-- Which tables appear here is decided by scripts/lookup-tables.txt," \
        "-- by hand. Nothing is added by pattern: a pattern that matches one" \
        "-- table too many commits real customer rows, permanently." \
        "--" \
        "-- Operational state (feature flags, tenants, per-installation" \
        "-- configuration) is NOT definition data and does not belong here." \
        "-- ============================================================" \
        ""
      for t in $tables; do
        printf -- '-- %s\n' "$t"
        # --column-inserts names every column. Longer lines, but a row survives
        # a column being added, and the diff of a changed label says which
        # column changed instead of which position did.
        pg_dump "${CONN[@]}" --data-only --column-inserts --no-owner --no-privileges \
                --table="public.$t" 2>/dev/null \
          | grep '^INSERT INTO' | sort
        printf '\n'
      done
    } > "$LOOKUP_OUT"
    rows=$(grep -c '^INSERT INTO' "$LOOKUP_OUT" || true)
    tcount=$(printf '%s\n' $tables | wc -l | tr -d ' ')
    note "wrote $LOOKUP_OUT ($tcount tables, $rows rows)"
  fi
fi

warn "now update docs/project/data-model.md if the change needs explaining, and move its verified_at"
