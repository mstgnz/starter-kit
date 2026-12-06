.PHONY: install run lint typecheck test build audit check image

APP := starter-panel
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo dev)

# Installs exactly what package-lock.json pins.
install:
	npm ci

run:
	npm run dev

lint:
	npm run lint

# next typegen writes the route types (PageProps, LayoutProps, RouteContext, next/root-params)
# that tsc needs before a build has run.
typecheck:
	npm run typecheck

test:
	npm test

build:
	npm run build

# Fails on a high or critical advisory in a dependency the image ships (security.md §10).
audit:
	npm audit --omit=dev --audit-level=high

# The full gate, the same one CI runs.
check: lint typecheck test build

image:
	docker build -t $(APP):$(COMMIT) .
