.PHONY: run build test test-db test-db-down test-integration cover lint vuln check image

APP := starter-api
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo dev)

# Tools pinned so the gate cannot change under a commit; the vulnerability database is
# still read live on every run.
GOLANGCI_LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOVULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.10.0

# Throwaway Postgres for the integration suites: --rm (stopping it deletes it), no volume,
# loopback only, trust auth. Docker picks the host port; a fixed one can belong to another
# project's database. The suites connect as the app role, as production does.
PG_IMAGE := postgres:19.0-alpine
TEST_DB_CONTAINER := starter-test-db
TEST_DB_NAME := starter_test
TEST_DB_PORT = $(shell docker port $(TEST_DB_CONTAINER) 5432/tcp 2>/dev/null | head -n 1 | sed 's/.*://')
TEST_DATABASE_URL = postgres://starter_app@127.0.0.1:$(TEST_DB_PORT)/$(TEST_DB_NAME)?sslmode=disable

run:
	go run ./cmd/api serve

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.commit=$(COMMIT)" -o bin/$(APP) ./cmd/api

test:
	go test -race -shuffle=on -count=1 ./...

# Starts the container, creates the roles and loads ../struct.sql as the writer. Make
# expands a recipe before its first line runs, so the port is read in the shell.
test-db:
	docker run --rm -d --name $(TEST_DB_CONTAINER) -e POSTGRES_HOST_AUTH_METHOD=trust \
		-p 127.0.0.1::5432 $(PG_IMAGE) >/dev/null
	until docker exec $(TEST_DB_CONTAINER) pg_isready -q -h 127.0.0.1 -U postgres; do sleep 1; done
	port="$$(docker port $(TEST_DB_CONTAINER) 5432/tcp | head -n 1 | sed 's/.*://')"; \
	PGUSER=postgres ../scripts/db-roles-apply.sh --host 127.0.0.1 --port "$$port" --dbname $(TEST_DB_NAME) && \
	PGUSER=starter_writer psql -X -q -o /dev/null -v ON_ERROR_STOP=1 -h 127.0.0.1 -p "$$port" -d $(TEST_DB_NAME) -f ../struct.sql

test-db-down:
	docker stop $(TEST_DB_CONTAINER) >/dev/null

# The integration suites commit rows and reset them between tests, so packages run one at
# a time (-p 1). Each suite refuses a database not named *_test or holding users.
test-integration:
	STARTER_TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 -p 1 -tags integration ./...

# Unit and integration profiles merged over every package under internal/; fails under
# .coverage-floor. Needs test-db running.
cover:
	mkdir -p coverage
	TZ=UTC go test -race -shuffle=on -count=1 -coverpkg=./internal/... -coverprofile=coverage/unit.out ./...
	TZ=UTC STARTER_TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 -p 1 -tags integration \
		-coverpkg=./internal/... -coverprofile=coverage/integration.out ./...
	./scripts/coverage-merge.sh --floor "$$(cat .coverage-floor)" coverage/unit.out coverage/integration.out

lint:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	go vet ./...
	go vet -tags integration ./...
	$(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) run --build-tags integration ./...

vuln:
	$(GOVULNCHECK) ./...

# The gate CI runs: lint, then a fresh test database, coverage, and the database stopped
# on the way out whatever happened.
check: lint
	@set -e; $(MAKE) test-db; trap '$(MAKE) test-db-down' EXIT; $(MAKE) cover

image:
	docker build --build-arg COMMIT=$(COMMIT) -t $(APP):$(COMMIT) .
