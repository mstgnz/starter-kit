#!/usr/bin/env bash
# Prepares the local compose database on every `docker compose up`: the three roles of
# db-roles.sql (once), the app and reader passwords from the root .env, then every pending
# migration as starter_writer. It runs in the db-init service only and refuses any other
# host. Running it twice changes nothing the first run did not.
#
# Environment, set by docker-compose.yml: PGHOST, PGPORT, PGUSER and PGPASSWORD (the local
# superuser), DB_NAME, STARTER_APP_PASSWORD, STARTER_READER_PASSWORD.
# The script deletes nothing. To start over, remove the db-data volume.
set -euo pipefail

host="${PGHOST:?PGHOST is not set}"
port="${PGPORT:?PGPORT is not set}"
dbname="${DB_NAME:?DB_NAME is not set}"
: "${STARTER_APP_PASSWORD:?STARTER_APP_PASSWORD is not set}"
: "${STARTER_READER_PASSWORD:?STARTER_READER_PASSWORD is not set}"

if [ "$host" != "db" ]; then
	echo "dev-db-init: refusing host $host: the compose database only" >&2
	exit 2
fi

dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
psql_admin=(psql -X -q -v ON_ERROR_STOP=1 -h "$host" -p "$port")

roles=$("${psql_admin[@]}" -At -d postgres -c \
	"SELECT count(*) FROM pg_roles WHERE rolname IN ('starter_writer', 'starter_app', 'starter_reader')")
case "$roles" in
3) ;;
0) bash "$dir/db-roles-apply.sh" --host "$host" --port "$port" --dbname "$dbname" ;;
*)
	# A failed ALTER ROLE below would put its statement, password included, in the server log.
	echo "dev-db-init: $roles of the 3 roles exist; remove the db-data volume and run up again" >&2
	exit 1
	;;
esac

# The passwords travel as psql variables read from the environment, so no value appears
# on a command line or in this file.
"${psql_admin[@]}" -d postgres <<'SQL'
\getenv app_password STARTER_APP_PASSWORD
\getenv reader_password STARTER_READER_PASSWORD
ALTER ROLE starter_app PASSWORD :'app_password';
ALTER ROLE starter_reader PASSWORD :'reader_password';
SQL
echo "dev-db-init: role passwords set"

# The superuser logs in and acts as starter_writer for the whole session, so every object
# belongs to the writer and the writer's default privileges give starter_app its grants.
# The writer itself needs no password on a local database.
PGOPTIONS="-c role=starter_writer" bash "$dir/migrate.sh" --host "$host" --port "$port" --dbname "$dbname" --apply
