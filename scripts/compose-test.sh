#!/usr/bin/env bash
# Tests docker-compose.yml and scripts/dev-db-init.sh without building an image:
#  - the compose model: every published port on 127.0.0.1 (at least 4), no container_name,
#    no restart, no published API port, every bind mount read-only, and each missing secret
#    stops compose with its name;
#  - the host guard: db-init with any PGHOST but db exits 2 without connecting;
#  - a partial role set: db-init refuses it before it sets a password;
#  - db-init twice on a throwaway database (tmpfs, no volume, no published port): the writer
#    owns every object, starter_app has DML and nothing more, the reader is read-only, both
#    sign in over the compose network with their .env password and a wrong one fails, and
#    the second run changes nothing.
#
# Each run writes its throwaway env file, override and logs to a new folder in .compose-test/.
# It ends with `docker compose down` on its own project, starter-compose-test: containers and
# network. The project never has a volume, and the test checks that.
#
# Usage: scripts/compose-test.sh, or make compose-test.
set -euo pipefail
set -o noclobber

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
project="starter-compose-test"
secrets=(POSTGRES_PASSWORD STARTER_APP_PASSWORD STARTER_READER_PASSWORD JWT_SECRET)

mkdir -p "$repo/.compose-test"
run="$(mktemp -d "$repo/.compose-test/run-XXXXXX")"
echo "compose-test: env, override and logs in $run"

# Throwaway secrets, readable by this user only. The shell's own values are ignored below,
# so a developer's exported variables cannot leak into or change the test.
app_password="$(openssl rand -hex 32)"
reader_password="$(openssl rand -hex 32)"
(
	umask 077
	{
		printf 'POSTGRES_PASSWORD=%s\n' "$(openssl rand -hex 32)"
		printf 'STARTER_APP_PASSWORD=%s\n' "$app_password"
		printf 'STARTER_READER_PASSWORD=%s\n' "$reader_password"
		printf 'JWT_SECRET=%s\n' "$(openssl rand -hex 32)"
	} >"$run/test.env"
)

# The database on a tmpfs with no host port, so nothing outlives the containers.
cat >"$run/override.yml" <<'YAML'
services:
  db:
    volumes: !reset []
    ports: !reset []
    tmpfs:
      - /var/lib/postgresql
volumes: !reset {}
YAML

unset_secrets=()
for name in "${secrets[@]}" DB_PORT PANEL_PORT WEB_PORT MAILPIT_PORT; do
	unset_secrets+=(-u "$name")
done

# compose ENV_FILE ARGS...: the kit's compose file as this project, with only ENV_FILE.
compose() {
	local env_file="$1"
	shift
	env "${unset_secrets[@]}" docker compose -p "$project" --project-directory "$repo" \
		--env-file "$env_file" -f "$repo/docker-compose.yml" "$@"
}
# stack ARGS...: the same with the test env file and the throwaway-database override.
stack() { compose "$run/test.env" -f "$run/override.yml" "$@"; }

trap 'stack down >"$run/down.log" 2>&1 || echo "compose-test: down failed; see $run/down.log" >&2' EXIT

fail() {
	echo "compose-test: FAIL $*" >&2
	return 1
}

# expect WHAT GOT WANT
expect() { [ "$2" = "$3" ] || fail "$1: got '$2', want '$3'"; }

# expect_log FILE TEXT: the log holds TEXT.
expect_log() { grep -qF -- "$2" "$run/$1" || fail "$1 lacks '$2'"; }

# on DB SQL: runs SQL as the superuser inside the db container and prints the result unaligned.
on() { stack exec -T db psql -X -q -At -v ON_ERROR_STOP=1 -U postgres -d "$1" -c "$2"; }
q() { on starter "$1"; }

# login ROLE PASSWORD SQL: signs in from another container over the compose network, where
# pg_hba asks for the password, and runs SQL.
login() {
	stack run --rm -T --no-deps -e PGPASSWORD="$2" --entrypoint psql db-init \
		-X -q -At -h db -U "$1" -d starter -c "$3"
}

# init STEP: one db-init run against the running db, as `docker compose up` starts it; its
# output goes to STEP.log and its exit status is returned.
init() { stack run --rm -T --no-deps db-init >"$run/$1.log" 2>&1; }

case_model() {
	stack config --format json >"$run/model.json" 2>"$run/model.err" ||
		fail "config failed; see $run/model.err" || return 1
	compose "$run/test.env" config --format json >"$run/model-plain.json" 2>>"$run/model.err" ||
		fail "config without the override failed; see $run/model.err" || return 1
	local m="$run/model-plain.json"

	expect "published ports (floor)" "$(jq '[.services[].ports[]?] | length >= 4' "$m")" true || return 1
	expect "ports off 127.0.0.1" \
		"$(jq -r '[.services | to_entries[] | .key as $s | .value.ports[]? | select(.host_ip != "127.0.0.1") | $s] | join(",")' "$m")" "" || return 1
	expect "container_name or restart set" \
		"$(jq -r '[.services | to_entries[] | select(.value.container_name != null or .value.restart != null) | .key] | join(",")' "$m")" "" || return 1
	expect "api published ports" "$(jq '.services.api.ports // [] | length' "$m")" 0 || return 1
	expect "writable bind mounts" \
		"$(jq -r '[.services | to_entries[] | .key as $s | .value.volumes[]? | select(.type == "bind" and .read_only != true) | "\($s):\(.target)"] | join(",")' "$m")" "" || return 1

	# Each secret on its own: an env file without it must stop compose and name it.
	local name other
	for name in "${secrets[@]}"; do
		(
			umask 077
			for other in "${secrets[@]}"; do
				[ "$other" = "$name" ] || printf '%s=x\n' "$other"
			done >"$run/without-$name.env"
		)
		if compose "$run/without-$name.env" config --quiet >"$run/without-$name.log" 2>&1; then
			fail "compose started without $name" || return 1
		fi
		expect_log "without-$name.log" "set $name in .env" || return 1
	done
}

case_host_guard() {
	local status=0
	stack run --rm -T --no-deps -e PGHOST=elsewhere db-init >"$run/guard.log" 2>&1 || status=$?
	expect "exit status with PGHOST=elsewhere" "$status" 2 || return 1
	expect_log guard.log "dev-db-init: refusing host elsewhere" || return 1
}

# A partial role set is refused before any ALTER ROLE, whose failure would log a password.
case_partial_roles() {
	stack up -d --wait db >"$run/db-up.log" 2>&1 || fail "db did not become healthy; see $run/db-up.log" || return 1
	on postgres "CREATE ROLE starter_writer NOLOGIN" >/dev/null || return 1
	local status=0
	init 0-partial || status=$?
	on postgres "DROP ROLE starter_writer" >/dev/null || return 1
	expect "exit status with 1 of the 3 roles" "$status" 1 || return 1
	expect_log 0-partial.log "dev-db-init: 1 of the 3 roles exist" || return 1
}

case_init_twice() {
	stack up -d --wait db >"$run/db-up-again.log" 2>&1 || fail "db did not become healthy; see $run/db-up-again.log" || return 1
	init 1-first || fail "the first db-init exited $?; see $run/1-first.log" || return 1
	expect_log 1-first.log "db-roles-apply: roles applied" || return 1
	expect_log 1-first.log "dev-db-init: role passwords set" || return 1

	local files
	files="$(find "$repo/migrations" -maxdepth 1 -name '*.sql' | wc -l | tr -d ' ')"
	expect "applied migrations" "$(q "SELECT count(*) FROM schema_migrations")" "$files" || return 1

	# Every relation and function in public belongs to the writer; at least one table exists.
	expect "tables in public (floor)" "$(q "SELECT count(*) >= 1 FROM pg_tables WHERE schemaname = 'public'")" t || return 1
	expect "objects not owned by starter_writer" "$(q "
		SELECT count(*) FROM (
			SELECT c.relowner AS owner FROM pg_class c
			JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public'
			UNION ALL
			SELECT p.proowner FROM pg_proc p
			JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public'
		) o WHERE pg_get_userbyid(o.owner) <> 'starter_writer'")" 0 || return 1

	# starter_app: DML through the writer's default privileges, never TRUNCATE or CREATE.
	expect "starter_app INSERT on users" "$(q "SELECT has_table_privilege('starter_app', 'public.users', 'INSERT')")" t || return 1
	expect "tables starter_app may TRUNCATE" "$(q "
		SELECT count(*) FROM pg_tables WHERE schemaname = 'public'
		AND has_table_privilege('starter_app', format('%I.%I', schemaname, tablename), 'TRUNCATE')")" 0 || return 1
	expect "starter_app CREATE on public" "$(q "SELECT has_schema_privilege('starter_app', 'public', 'CREATE')")" f || return 1

	# starter_reader: no write privilege on any table.
	expect "tables starter_reader may write" "$(q "
		SELECT count(*) FROM pg_tables WHERE schemaname = 'public'
		AND (has_table_privilege('starter_reader', format('%I.%I', schemaname, tablename), 'INSERT')
		  OR has_table_privilege('starter_reader', format('%I.%I', schemaname, tablename), 'UPDATE')
		  OR has_table_privilege('starter_reader', format('%I.%I', schemaname, tablename), 'DELETE')
		  OR has_table_privilege('starter_reader', format('%I.%I', schemaname, tablename), 'TRUNCATE'))")" 0 || return 1

	# Both roles sign in with the .env password over the network; a wrong password fails.
	expect "starter_app sign-in" "$(login starter_app "$app_password" "SELECT current_user" 2>"$run/login-app.err")" starter_app || return 1
	expect "starter_reader sign-in, read-only" \
		"$(login starter_reader "$reader_password" "SHOW default_transaction_read_only" 2>"$run/login-reader.err")" on || return 1
	if login starter_app "wrong-$app_password" "SELECT 1" >"$run/login-wrong.log" 2>&1; then
		fail "starter_app signed in with a wrong password" || return 1
	fi

	local before after
	before="$(q "SELECT string_agg(version || '@' || applied_at, ',' ORDER BY version) FROM schema_migrations")"

	init 2-second || fail "the second db-init exited $?; see $run/2-second.log" || return 1
	expect_log 2-second.log "migrate: nothing pending" || return 1
	if grep -qF "db-roles-apply" "$run/2-second.log"; then
		fail "the second run applied the roles again; see $run/2-second.log" || return 1
	fi
	after="$(q "SELECT string_agg(version || '@' || applied_at, ',' ORDER BY version) FROM schema_migrations")"
	expect "schema_migrations after the second run" "$after" "$before" || return 1

	expect "volumes of $project" \
		"$(docker volume ls -q --filter "label=com.docker.compose.project=$project" | wc -l | tr -d ' ')" 0 || return 1
}

failures=0
for c in case_model case_host_guard case_partial_roles case_init_twice; do
	if "$c"; then
		echo "compose-test: ok   $c"
	else
		echo "compose-test: FAIL $c" >&2
		failures=$((failures + 1))
	fi
done
if [ "$failures" -gt 0 ]; then
	echo "compose-test: ${failures} case(s) failed; logs in $run" >&2
	exit 1
fi
echo "compose-test: all cases passed"
