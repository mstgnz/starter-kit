#!/usr/bin/env bash
# Creates a local database and applies scripts/db-roles.sql to it WITH COMMIT. For the
# throwaway test and schema containers and the local compose database only: it refuses
# any host but the loopback address and the compose service.
#
# Usage: db-roles-apply.sh --host H --port P --dbname D
# The admin user and its password come from PGUSER and PGPASSWORD (or ~/.pgpass).
set -euo pipefail

host="" port="" dbname=""
while [ $# -gt 0 ]; do
	case "$1" in
	--host) host="${2:?--host needs a value}"; shift 2 ;;
	--port) port="${2:?--port needs a value}"; shift 2 ;;
	--dbname) dbname="${2:?--dbname needs a value}"; shift 2 ;;
	*) echo "db-roles-apply: unknown argument $1" >&2; exit 2 ;;
	esac
done
if [ -z "$host" ] || [ -z "$port" ] || [ -z "$dbname" ]; then
	echo "usage: db-roles-apply.sh --host H --port P --dbname D" >&2
	exit 2
fi
case "$host" in
127.0.0.1 | localhost | db) ;;
*) echo "db-roles-apply: refusing host $host: local databases only" >&2; exit 2 ;;
esac
if ! [[ "$dbname" =~ ^[a-z_][a-z0-9_]*$ ]]; then
	echo "db-roles-apply: database name must be lower-case letters, digits and _" >&2
	exit 2
fi

dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
echo "db-roles-apply: target ${host}:${port}/${dbname} as ${PGUSER:-<default user>}"

exists=$(psql -X -At -v ON_ERROR_STOP=1 -h "$host" -p "$port" -d postgres \
	-c "SELECT 1 FROM pg_database WHERE datname = '${dbname}'")
if [ "$exists" != "1" ]; then
	psql -X -q -v ON_ERROR_STOP=1 -h "$host" -p "$port" -d postgres -c "CREATE DATABASE ${dbname}"
fi

# The file ends in ROLLBACK for a person to review; here its last line becomes COMMIT.
last=$(grep -v '^[[:space:]]*$' "$dir/db-roles.sql" | tail -n 1)
if [ "$last" != "ROLLBACK;" ]; then
	echo "db-roles-apply: db-roles.sql must end in ROLLBACK;" >&2
	exit 2
fi
sed 's/^ROLLBACK;$/COMMIT;/' "$dir/db-roles.sql" |
	psql -X -q -v ON_ERROR_STOP=1 -h "$host" -p "$port" -d "$dbname" >/dev/null
echo "db-roles-apply: roles applied"
