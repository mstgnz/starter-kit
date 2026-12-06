#!/usr/bin/env bash
# Tests every mode of migrate.sh against fixture migrations in a throwaway Postgres (--rm,
# no host mount, loopback only, trust auth): the dry run, --apply, a rerun, a failing file,
# and a CREATE INDEX CONCURRENTLY that fails and is run again.
#
# migrate.sh reads the migrations/ folder beside its own, so each case copies it into a new
# folder of fixtures under .migrate-test/; migrations/ is never touched. Nothing is deleted
# or overwritten: every run writes a new folder, which can be removed by hand.
#
# Usage: scripts/migrate-test.sh, or make migrate-test. PG_IMAGE overrides the image.
set -euo pipefail
set -o noclobber

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
image="${PG_IMAGE:-postgres:19.0-alpine}"
container="starter-migrate-test-db"

mkdir -p "$repo/.migrate-test"
run="$(mktemp -d "$repo/.migrate-test/run-XXXXXX")"
echo "migrate-test: fixtures and logs in $run"

docker run --rm -d --name "$container" -e POSTGRES_HOST_AUTH_METHOD=trust \
	-p 127.0.0.1::5432 "$image" >/dev/null
trap 'docker stop "$container" >/dev/null' EXIT
port="$(docker port "$container" 5432/tcp | head -n 1 | sed 's/.*://')"
tries=0
until docker exec "$container" pg_isready -q -h 127.0.0.1 -U postgres; do
	tries=$((tries + 1))
	if [ "$tries" -ge 60 ]; then
		echo "migrate-test: Postgres did not accept connections within 60 s" >&2
		exit 1
	fi
	sleep 1
done

# q DB SQL: runs SQL as the superuser and prints the result unaligned.
q() { psql -X -q -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -p "$port" -U postgres -d "$1" -c "$2"; }

# new_case CASE DB: a folder with a copy of migrate.sh and an empty migrations/, and a database.
new_case() {
	mkdir -p "$run/$1/scripts" "$run/$1/migrations"
	cp "$repo/scripts/migrate.sh" "$run/$1/scripts/migrate.sh"
	q postgres "CREATE DATABASE $2" >/dev/null
}

# fixture CASE NAME: writes standard input to the case's migrations/NAME.sql.
fixture() { cat >"$run/$1/migrations/$2.sql"; }

# migrate CASE DB STEP [--apply]: runs the case's copy as the superuser; its output goes to
# STEP.log and its exit status is returned.
migrate() {
	local dir="$run/$1" db="$2" step="$3"
	shift 3
	PGUSER=postgres bash "$dir/scripts/migrate.sh" --host 127.0.0.1 --port "$port" --dbname "$db" "$@" \
		>"$dir/$step.log" 2>&1
}

fail() {
	echo "migrate-test: FAIL $*" >&2
	return 1
}

# expect WHAT GOT WANT
expect() { [ "$2" = "$3" ] || fail "$1: got '$2', want '$3'"; }

# expect_log CASE STEP TEXT: the step's output holds TEXT.
expect_log() { grep -qF -- "$3" "$run/$1/$2.log" || fail "$1/$2: output lacks '$3'; see $run/$1/$2.log"; }

versions() { q "$1" "SELECT coalesce(string_agg(version, ',' ORDER BY version), '') FROM schema_migrations"; }
absent() { q "$1" "SELECT to_regclass('public.$2') IS NULL"; }
valid() { q "$1" "SELECT indisvalid FROM pg_index WHERE indexrelid = 'public.$2'::regclass"; }

case_modes() {
	local c=modes db=mt_modes
	new_case "$c" "$db" || return 1
	# Defaults the no-transaction branch must clear: a concurrent build that times out
	# leaves an invalid index behind.
	q "$db" "ALTER DATABASE $db SET lock_timeout = '1min'" >/dev/null || return 1
	q "$db" "ALTER DATABASE $db SET statement_timeout = '10min'" >/dev/null || return 1
	fixture "$c" 209901010000_a <<-'SQL'
		CREATE TABLE probe_a (id int NOT NULL);
	SQL
	fixture "$c" 209901010001_b <<-'SQL'
		-- migrate: no-transaction
		DO $$
		BEGIN
		IF current_setting('lock_timeout') <> '0' OR current_setting('statement_timeout') <> '0' THEN
		RAISE EXCEPTION 'no-transaction file runs with lock_timeout % and statement_timeout %',
		current_setting('lock_timeout'), current_setting('statement_timeout');
		END IF;
		END $$;
		CREATE INDEX CONCURRENTLY IF NOT EXISTS probe_a_id ON probe_a (id);
	SQL
	fixture "$c" 209901010002_c <<-'SQL'
		CREATE TABLE probe_c (id int);
	SQL

	# The dry run runs the transactional files and rolls back; the no-transaction file is
	# listed as not run.
	migrate "$c" "$db" 1-dry-run || fail "$c/1-dry-run exited $?" || return 1
	expect_log "$c" 1-dry-run "dry run skipped 209901010001_b.sql" || return 1
	expect_log "$c" 1-dry-run "(1 file(s) not run)" || return 1
	expect "dry run left schema_migrations" "$(absent "$db" schema_migrations)" t || return 1
	expect "dry run left probe_a" "$(absent "$db" probe_a)" t || return 1

	# --apply commits every file; the concurrent index is valid.
	migrate "$c" "$db" 2-apply --apply || fail "$c/2-apply exited $?" || return 1
	expect "versions after apply" "$(versions "$db")" \
		"209901010000_a,209901010001_b,209901010002_c" || return 1
	expect "probe_a_id valid" "$(valid "$db" probe_a_id)" t || return 1

	migrate "$c" "$db" 3-rerun --apply || fail "$c/3-rerun exited $?" || return 1
	expect_log "$c" 3-rerun "migrate: nothing pending" || return 1

	# A failing file stops the run: it rolls back, and no later file runs.
	fixture "$c" 209901010003_d <<-'SQL'
		CREATE TABLE probe_d (id int);
		SELECT 1 / 0;
	SQL
	fixture "$c" 209901010004_e <<-'SQL'
		CREATE TABLE probe_e (id int);
	SQL
	if migrate "$c" "$db" 4-failing --apply; then
		fail "$c/4-failing: a failing file exited 0" || return 1
	fi
	expect "probe_d after its failure" "$(absent "$db" probe_d)" t || return 1
	expect "probe_e after an earlier failure" "$(absent "$db" probe_e)" t || return 1
	expect "versions after the failure" "$(versions "$db")" \
		"209901010000_a,209901010001_b,209901010002_c" || return 1
}

case_failed_concurrent_index() {
	local c=cic db=mt_cic
	new_case "$c" "$db" || return 1
	fixture "$c" 209901010000_f <<-'SQL'
		CREATE TABLE probe_f (id int NOT NULL);
		INSERT INTO probe_f VALUES (1), (1);
	SQL
	fixture "$c" 209901010001_g <<-'SQL'
		-- migrate: no-transaction
		CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS probe_f_u ON probe_f (id);
	SQL

	# The build fails on the duplicate and leaves an invalid index behind.
	if migrate "$c" "$db" 1-apply --apply; then
		fail "$c/1-apply: a failing concurrent build exited 0" || return 1
	fi
	expect "probe_f_u after the failed build" "$(valid "$db" probe_f_u)" f || return 1
	expect "versions after the failed build" "$(versions "$db")" "209901010000_f" || return 1

	# Run again without the undo: IF NOT EXISTS skips the invalid index, so the run must
	# refuse to record the file and name the index.
	if migrate "$c" "$db" 2-rerun --apply; then
		fail "$c/2-rerun: a rerun over an invalid index exited 0" || return 1
	fi
	expect_log "$c" 2-rerun "public.probe_f_u" || return 1
	expect "versions after the refused rerun" "$(versions "$db")" "209901010000_f" || return 1

	# The undo the header names, the data fix, then a clean run.
	q "$db" "DROP INDEX CONCURRENTLY IF EXISTS probe_f_u" >/dev/null || return 1
	q "$db" "DELETE FROM probe_f a USING probe_f b WHERE a.ctid > b.ctid AND a.id = b.id" >/dev/null || return 1
	migrate "$c" "$db" 3-after-undo --apply || fail "$c/3-after-undo exited $?" || return 1
	expect "versions after the undo" "$(versions "$db")" "209901010000_f,209901010001_g" || return 1
	expect "probe_f_u after the undo" "$(valid "$db" probe_f_u)" t || return 1
}

failures=0
for c in case_modes case_failed_concurrent_index; do
	if "$c"; then
		echo "migrate-test: ok   $c"
	else
		echo "migrate-test: FAIL $c" >&2
		failures=$((failures + 1))
	fi
done
if [ "$failures" -gt 0 ]; then
	echo "migrate-test: ${failures} case(s) failed; logs in $run" >&2
	exit 1
fi
echo "migrate-test: all cases passed"
