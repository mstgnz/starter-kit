# Targets that span the repository. Each app has its own Makefile for its gate.
.PHONY: check schema schema-check migrate-test compose-test docs-check

PG_IMAGE := postgres:19.0-alpine
SCHEMA_CONTAINER := starter-schema-db
SCHEMA_DB := starter_schema

check:
	$(MAKE) -C api check
	$(MAKE) -C panel check
	$(MAKE) -C web check

# Builds the schema from migrations/ in a throwaway Postgres (--rm, no volume, loopback
# only, trust auth), as the roles production uses: db-roles-apply.sh, then migrate.sh
# --apply as the writer. schema-dump.sh runs inside the same image so pg_dump matches the
# server. $(1) is the directory struct.sql is written to. Docker picks a free host port:
# a fixed one can belong to another project's database.
define schema_build
	set -e; \
	docker run --rm -d --name $(SCHEMA_CONTAINER) -e POSTGRES_HOST_AUTH_METHOD=trust \
		-p 127.0.0.1::5432 $(PG_IMAGE) >/dev/null; \
	trap 'docker stop $(SCHEMA_CONTAINER) >/dev/null' EXIT; \
	port=$$(docker port $(SCHEMA_CONTAINER) 5432/tcp | head -n 1 | sed 's/.*://'); \
	until docker exec $(SCHEMA_CONTAINER) pg_isready -q -h 127.0.0.1 -U postgres; do sleep 1; done; \
	PGUSER=postgres scripts/db-roles-apply.sh --host 127.0.0.1 --port "$$port" --dbname $(SCHEMA_DB); \
	PGUSER=starter_writer scripts/migrate.sh --host 127.0.0.1 --port "$$port" --dbname $(SCHEMA_DB) --apply; \
	docker run --rm --network container:$(SCHEMA_CONTAINER) --user "$$(id -u):$$(id -g)" \
		-v "$(CURDIR)/scripts:/work/scripts:ro" -v "$(1):/out" \
		-e DATABASE_URL="postgres://starter_writer@127.0.0.1:5432/$(SCHEMA_DB)?sslmode=disable" \
		-e OUT=/out/struct.sql -e LOOKUP_OUT=/out/lookup.sql \
		$(PG_IMAGE) bash /work/scripts/schema-dump.sh
endef

# Regenerates struct.sql. Run it in the same commit as a new migration.
schema:
	@$(call schema_build,$(CURDIR))

# Fails when struct.sql is not what migrations/ produce.
schema-check:
	@mkdir -p .schema-check
	@$(call schema_build,$(CURDIR)/.schema-check)
	@diff -u struct.sql .schema-check/struct.sql && echo "schema-check: struct.sql matches migrations/"

# Every mode of migrate.sh against fixture migrations in a throwaway Postgres. Each run
# writes its fixtures and logs to a new folder in .migrate-test/.
migrate-test:
	@PG_IMAGE=$(PG_IMAGE) scripts/migrate-test.sh

# docker-compose.yml and dev-db-init.sh, no image built: the compose model, the host guard,
# and db-init twice on a throwaway database. Each run writes its env file and logs to a new
# folder in .compose-test/ and ends by taking down its own project's containers and network.
compose-test:
	@scripts/compose-test.sh

# The documentation standard: docs/ shape, front matter, links, diagrams, and struct.sql
# not behind a migration. Run at the end of a task that changed docs/ or code a document
# covers; never part of check, CI or a git hook. Neither script connects to a database.
docs-check:
	@./scripts/check-docs.sh
	@./scripts/schema-dump.sh --check
