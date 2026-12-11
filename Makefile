# NewsGeister developer commands. Run `make help` for the list.
# How-to: docs/how-to/local-setup.md

BINARIES := web worker fetcher eval
RUN := scripts/run.sh
APP_PORT = $(or $(shell grep -s '^APP_PORT=' .env | cut -d= -f2),8004)

# The app container runs as you, so the files it writes stay yours.
export HOST_UID := $(shell id -u)
export HOST_GID := $(shell id -g)

.DEFAULT_GOAL := help
.PHONY: help setup start services shell laya stop logs psql dev web components mollie-fake worker fetcher scheduler fetch-once scoring \
	score-backfill eval migrate migrate-fresh db-reset seed seed-social test lint check-internal build

help: ## List the make targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## First-time setup: .env with an app key, npm packages
	@test -f .env || (cp .env.example .env && go run . key:generate)
	npm ci --no-audit --no-fund

start: ## Run everything in Docker: the app (migrated, reloading) on APP_PORT, Postgres, MinIO, Mailpit
	@echo "The first start installs packages and compiles for a few minutes: make logs shows progress."
	docker compose up -d --build --wait app mailpit
	@echo "NewsGeister: http://localhost:$(APP_PORT)"

services: ## Start only Postgres, MinIO and Mailpit: for the tests and for make dev on your machine
	docker compose up -d --wait postgres minio mailpit
	docker compose up minio-setup

shell: ## Open a shell in the app container (e.g. go run . db:seed sources)
	docker compose exec app bash

laya: ## Build (first time, ~3 GB) and start the Laya decision server, for make scoring
	docker compose --profile laya up -d --build --wait laya

stop: ## Stop app processes started via make, then the containers (the app's too)
	scripts/stop.sh

logs: ## Follow the container logs
	docker compose logs -f

psql: ## Open a psql shell on the dev database
	docker compose exec postgres psql -U postgres newsgeister

dev: ## Without Docker: web server, queue worker and Vite with reload (needs make services, not make start)
	$(RUN) dev sh -c 'if command -v laravel >/dev/null; then laravel dev; else npm run dev; fi'

web: ## Run only the web server (no reload; build assets with `npm run build` first)
	$(RUN) web go run ./cmd/web

components: ## Build assets, start the web server and print the component library URL
	@grep -q '^APP_ENV=local' .env || { echo "/dev/components needs APP_ENV=local in .env"; exit 1; }
	docker compose up -d --wait postgres
	npm run build
	@echo "Component library: http://localhost:$(APP_PORT)/dev/components"
	$(RUN) web go run ./cmd/web

mollie-fake: ## Run a fake Mollie for trying billing without a key (docs/how-to/billing.md)
	go run ./cmd/molliefake

worker: ## Run the queue worker on every queue (mail, billing, discovery, reading, agent, ingest, scoring) and the agent worker
	go build -o storage/framework/worker ./cmd/worker
	$(RUN) worker scripts/workers.sh storage/framework/worker

fetcher: ## Run the feed fetcher: polls due sources until stopped
	$(RUN) fetcher go run ./cmd/fetcher

scheduler: ## Run the scheduler (raw HTML pruning, re-queueing items whose job was lost)
	$(RUN) scheduler go run . schedule:work

fetch-once: ## Fetch every due source once, queue new items, then exit
	go run ./cmd/fetcher --once

scoring: ## Run two more workers for scoring alone: enrich, and summaries + shadow (needs Laya: make laya)
	$(RUN) scoring sh -c 'go run ./cmd/worker --queue=enrich-preview,enrich & go run ./cmd/worker --queue=summaries,shadow & wait'

score-backfill: ## Queue scoring for items without it (SINCE=7d, SCORER=name)
	go run . scoring:backfill --since=$(or $(SINCE),7d) $(if $(SCORER),--scorer=$(SCORER))

eval: ## Score the eval set (SCORER=laya-multilingual SPLIT=dev) and store the run
	go run ./cmd/eval --task signals $(if $(SCORER),--scorer $(SCORER)) --split $(or $(SPLIT),dev)

migrate: ## Run pending migrations
	go run . migrate

migrate-fresh: ## Drop all tables and run every migration (dev data is lost)
	go run . migrate:fresh

db-reset: migrate-fresh ## Same as migrate-fresh

seed: ## Load the seed sources (database/seeders/data/sources.json)
	go run . db:seed sources

seed-social: ## Demo people @mara, @jonas, @lea (paid) with friends and recommendations; never in production (docs/how-to/social.md)
	go run . db:seed social

test: ## Run all tests: Go (needs make start or make services) and frontend type check
	go test ./...
	npm run types:check

lint: ## gofmt, go vet, internal/ import rule, frontend lint and format
	@out=$$(gofmt -l $$(go list -f '{{.Dir}}' ./...)); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi
	go vet ./...
	scripts/check-internal-imports.sh
	npm run check

check-internal: ## Check that internal/ doesn't import Laravel Go
	scripts/check-internal-imports.sh

build: ## Build frontend assets and all binaries into bin/
	npm run build
	@mkdir -p bin
	@for b in $(BINARIES); do echo "go build -o bin/$$b ./cmd/$$b"; go build -o bin/$$b ./cmd/$$b || exit 1; done
