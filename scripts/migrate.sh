#!/usr/bin/env bash
# Applies the pending files of migrations/ in name order and records each in
# schema_migrations. A dry run by default; only --apply commits.
#
# With --apply each file runs in its own transaction with its schema_migrations row, and
# the run stops at the first failure. A file whose first line is exactly
#   -- migrate: no-transaction
# runs outside a transaction, statement by statement, for CREATE INDEX CONCURRENTLY,
# which keeps a live table writable during the build. It runs with no lock or statement
# timeout, because a concurrent build waits for every older transaction and a timeout
# leaves an invalid index; the file may set its own. A failed build also leaves an
# invalid index, which IF NOT EXISTS skips on a rerun, so the file is not recorded while
# any index in the public schema is invalid: the run stops and names it. Undo a half-run
# first (DROP INDEX CONCURRENTLY IF EXISTS <name>, as the file's header says), then run
# again.
# The dry run runs every other pending file in one transaction, in order, and rolls back;
# no-transaction files are listed and skipped, because they cannot be rolled back.
# No file holds BEGIN or COMMIT itself.
#
# Usage: migrate.sh --host H --port P --dbname D [--apply]
# Run it as the <db>_writer role: PGUSER and PGPASSWORD (or ~/.pgpass) in the
# environment, never on the command line or in a file this repository holds.
#
# The script deletes no file. Undo of a committed run is the undo SQL in the header of
# each migration it applied.
set -euo pipefail

host="" port="" dbname="" apply=0
while [ $# -gt 0 ]; do
	case "$1" in
	--host) host="${2:?--host needs a value}"; shift 2 ;;
	--port) port="${2:?--port needs a value}"; shift 2 ;;
	--dbname) dbname="${2:?--dbname needs a value}"; shift 2 ;;
	--apply) apply=1; shift ;;
	*) echo "migrate: unknown argument $1" >&2; exit 2 ;;
	esac
done
if [ -z "$host" ] || [ -z "$port" ] || [ -z "$dbname" ]; then
	echo "usage: migrate.sh --host H --port P --dbname D [--apply]" >&2
	exit 2
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
psql_base=(psql -X -v ON_ERROR_STOP=1 -h "$host" -p "$port" -d "$dbname")

echo "migrate: target ${host}:${port}/${dbname} as ${PGUSER:-<default user>}"
if [ "$apply" -eq 1 ]; then
	echo "migrate: mode APPLY (commits)"
else
	echo "migrate: mode dry run (rolls back; add --apply to commit)"
fi

have_table=$("${psql_base[@]}" -At -c "SELECT to_regclass('public.schema_migrations') IS NOT NULL")
applied=""
if [ "$have_table" = "t" ]; then
	applied=$("${psql_base[@]}" -At -c "SELECT version FROM schema_migrations ORDER BY version")
fi

pending=()
for f in "$root"/migrations/*.sql; do
	[ -e "$f" ] || continue
	name=$(basename "$f" .sql)
	if ! [[ "$name" =~ ^[0-9]{12}_[a-z0-9_]+$ ]]; then
		echo "migrate: $name.sql is not named <yyyymmddhhmm>_<words>.sql" >&2
		exit 2
	fi
	if ! printf '%s\n' "$applied" | grep -qx "$name"; then
		pending+=("$f")
	fi
done

if [ "${#pending[@]}" -eq 0 ]; then
	echo "migrate: nothing pending"
	exit 0
fi
no_transaction() { [ "$(head -n 1 "$1" | tr -d '\r')" = "-- migrate: no-transaction" ]; }

echo "migrate: pending:"
for f in "${pending[@]}"; do
	if no_transaction "$f"; then
		echo "  $(basename "$f") (no-transaction)"
	else
		echo "  $(basename "$f")"
	fi
done

# Sent only when the table is missing; IF NOT EXISTS covers a run that raced this one.
create_table=""
if [ "$have_table" != "t" ]; then
	create_table="CREATE TABLE IF NOT EXISTS schema_migrations (
    version    text        PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);"
fi
# The version is safe to quote: every name passed the pattern above.
record() { echo "INSERT INTO schema_migrations (version) VALUES ('$(basename "$1" .sql)');"; }

# Stops a no-transaction file before its record while an index is invalid: a concurrent
# build that failed or is still running leaves one.
refuse_invalid_index() {
	cat <<'SQL'
DO $$
DECLARE bad text;
BEGIN
    SELECT string_agg(format('%I.%I', n.nspname, c.relname), ', ' ORDER BY c.relname) INTO bad
    FROM pg_index i
    JOIN pg_class c ON c.oid = i.indexrelid
    JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE NOT i.indisvalid AND n.nspname = 'public';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'invalid index %: a concurrent build failed or is still running; undo it with DROP INDEX CONCURRENTLY, then run again', bad;
    END IF;
END $$;
SQL
}

if [ "$apply" -eq 0 ]; then
	skipped=0
	{
		echo "BEGIN;"
		echo "SET LOCAL lock_timeout = '5s';"
		echo "SET LOCAL statement_timeout = '5min';"
		echo "$create_table"
		for f in "${pending[@]}"; do
			if no_transaction "$f"; then
				continue
			fi
			cat "$f"
			echo
			record "$f"
		done
		echo "SELECT version, applied_at FROM schema_migrations ORDER BY version;"
		echo "ROLLBACK;"
	} | "${psql_base[@]}" -q
	for f in "${pending[@]}"; do
		if no_transaction "$f"; then
			echo "migrate: dry run skipped $(basename "$f"): a no-transaction file cannot be rolled back"
			skipped=$((skipped + 1))
		fi
	done
	echo "migrate: dry run rolled back; nothing changed (${skipped} file(s) not run)"
	exit 0
fi

if [ -n "$create_table" ]; then
	"${psql_base[@]}" -q -c "$create_table"
fi
done_count=0
for f in "${pending[@]}"; do
	if no_transaction "$f"; then
		{
			echo "SET lock_timeout = 0;"
			echo "SET statement_timeout = 0;"
			cat "$f"
			echo
			refuse_invalid_index
			record "$f"
		} | "${psql_base[@]}" -q
	else
		{
			echo "BEGIN;"
			echo "SET LOCAL lock_timeout = '5s';"
			echo "SET LOCAL statement_timeout = '5min';"
			cat "$f"
			echo
			record "$f"
			echo "COMMIT;"
		} | "${psql_base[@]}" -q
	fi
	done_count=$((done_count + 1))
	echo "migrate: committed $(basename "$f")"
done
"${psql_base[@]}" -c "SELECT version, applied_at FROM schema_migrations ORDER BY version;"
echo "migrate: committed ${done_count} file(s)"
