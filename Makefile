# NewsGeister developer commands. Run `make help` for the list.
# How-to: docs/how-to/local-setup.md

BINARIES := web worker fetcher eval
RUN := scripts/run.sh

.DEFAULT_GOAL := help
.PHONY: help setup start laya stop logs psql dev dev-stop-check web components mollie-fake worker fetcher scheduler fetch-once scoring \
	score-backfill images-backfill eval digest-preview migrate migrate-fresh db-reset seed seed-social test lint check-internal build \
	browser-check mosaic-check backup restore-test image

help: ## List the make targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

setup: ## First-time setup: .env with an app key, npm packages
	@test -f .env || (cp .env.example .env && go run . key:generate)
	npm ci --no-audit --no-fund

start: ## Start the docker containers (Postgres, MinIO, Mailpit); Laya has its own target
	docker compose up -d --wait postgres minio mailpit
	docker compose up minio-setup

laya: ## Build (first time, ~3 GB) and start the Laya decision server, for make scoring
	docker compose --profile laya up -d --build --wait laya

stop: ## Stop app processes started via make, then the containers
	scripts/stop.sh

logs: ## Follow the container logs
	docker compose logs -f

psql: ## Open a psql shell on the dev database
	docker compose exec postgres psql -U postgres newsgeister

dev: ## Run web server, queue worker and Vite dev server with reload
	@scripts/dev-preflight.sh
	$(RUN) dev sh -c 'if command -v laravel >/dev/null; then laravel dev; else npm run dev; fi'

dev-stop-check: ## Check that Ctrl+C ends make dev within 15 s, leaves no process and keeps a cut-off job queued (Linux)
	scripts/dev-stop-check.sh

web: ## Run only the web server (no reload; build assets with `npm run build` first)
	$(RUN) web go run ./cmd/web

components: ## Build assets, start the web server and print the component library URL
	@grep -q '^APP_ENV=local' .env || { echo "/dev/components needs APP_ENV=local in .env"; exit 1; }
	docker compose up -d --wait postgres
	npm run build
	@echo "Component library: $$(grep '^APP_URL=' .env | cut -d= -f2-)/dev/components"
	$(RUN) web go run ./cmd/web

mollie-fake: ## Run a fake Mollie for trying billing without a key (docs/how-to/billing.md)
	go run ./cmd/molliefake

worker: ## Run the queue worker on every queue (mail, privacy, billing, digest, discovery, reading, agent, ingest, scoring) and the agent worker
	go build -o storage/framework/worker ./cmd/worker
	$(RUN) worker scripts/workers.sh storage/framework/worker

fetcher: ## Run the feed fetcher: polls due sources until stopped
	$(RUN) fetcher go run ./cmd/fetcher

scheduler: ## Run the scheduler (morning digests every minute, raw HTML pruning, re-queueing items whose job was lost)
	$(RUN) scheduler go run . schedule:work

fetch-once: ## Fetch every due source once, queue new items, then exit
	go run ./cmd/fetcher --once

scoring: ## Run two more workers for scoring alone: enrich, and summaries + shadow (needs Laya: make laya)
	$(RUN) scoring sh -c 'go run ./cmd/worker --queue=enrich-preview,enrich & go run ./cmd/worker --queue=summaries,shadow & wait'

score-backfill: ## Queue scoring for items without it (SINCE=7d, SCORER=name); FAILED=1 re-runs failed enrichments, ITEM=12,13 those failed items
	go run . scoring:backfill $(if $(ITEM),--item=$(ITEM),--since=$(or $(SINCE),7d) $(if $(SCORER),--scorer=$(SCORER)) $(if $(FAILED),--failed))

images-backfill: ## Queue picture fetches for recent items without one (SINCE=7d, FAILED=1 to try failed ones again)
	go run . images:backfill --since=$(or $(SINCE),7d) $(if $(FAILED),--failed)

eval: ## Score the eval set (SCORER=laya-multilingual SPLIT=dev) and store the run
	go run ./cmd/eval --task signals $(if $(SCORER),--scorer $(SCORER)) --split $(or $(SPLIT),dev)

migrate: ## Run pending migrations
	go run . migrate

migrate-fresh: ## Drop all tables and run every migration (dev data is lost)
	go run . migrate:fresh

db-reset: migrate-fresh ## Same as migrate-fresh

digest-preview: ## Send a person's morning digest now to Mailpit (or the log), recording nothing (handle=mara [language=de])
	@test -n "$(handle)" || { echo "usage: make digest-preview handle=mara [language=de]"; exit 1; }
	go run . digest:preview $(if $(language),--language=$(language)) $(handle)

seed: ## Load the seed sources (database/seeders/data/sources.json)
	go run . db:seed sources

seed-social: ## Demo people @mara, @jonas, @lea (paid) with friends and recommendations; never in production (docs/how-to/social.md)
	go run . db:seed social

backup: ## Back up the dev database to the local MinIO, encrypted with a throwaway key (docs/how-to/backups.md)
	scripts/backup-local.sh backup

restore-test: ## Restore the newest local backup into a database of its own, check it and drop it (after make backup)
	scripts/backup-local.sh restore-test

image: ## Build the production image newsgeister:dev (docs/how-to/deploy.md)
	docker build -t newsgeister:dev --build-arg APP_VERSION=$$(git describe --always --dirty) .

test: ## Run all tests: Go (needs `make start`) and frontend type check
	go test ./...
	npm run types:check

browser-check: ## Load the pages in Chromium; fail on any request to another host or CSP violation (app must run; EMAIL= PASSWORD= for signed-in pages)
	@node -e "require('playwright')" 2>/dev/null || { echo "needs Playwright: npm install -g playwright && npx playwright install chromium"; exit 1; }
	BASE_URL=$${BASE_URL:-$$(grep '^APP_URL=' .env | cut -d= -f2-)} node tests/browser/no-third-party.cjs

pwa-check: ## Check the installable app in Chromium: installable, worker, Offline page, no landing page in the app (app must run on a build)
	@node -e "require('playwright')" 2>/dev/null || { echo "needs Playwright: npm install -g playwright && npx playwright install chromium"; exit 1; }
	BASE_URL=$${BASE_URL:-$$(grep '^APP_URL=' .env | cut -d= -f2-)} node tests/browser/pwa.cjs

mosaic-check: ## Measure the Mosaic blocks at phone to 1920 px: holes over 24 px, reading order, over 120 px blank in a tile (app must run with APP_ENV=local)
	@node -e "require('playwright')" 2>/dev/null || { echo "needs Playwright: npm install -g playwright && npx playwright install chromium"; exit 1; }
	BASE_URL=$${BASE_URL:-$$(grep '^APP_URL=' .env | cut -d= -f2-)} node tests/browser/mosaic-gaps.cjs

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
