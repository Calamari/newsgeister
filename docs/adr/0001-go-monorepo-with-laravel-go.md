# ADR 0001: One Go module, Laravel Go for the web layer, framework-free domain

Status: accepted · 2026-12-10

## Context
We want one language for app, workers and crawlers. Laravel Go is a full-stack Go framework (routing, models, migrations, queues, durable workflows, Inertia, auth, policies, broadcasting). It is new; no version or stability statement is published on its overview page, and it requires Go 1.27+. Crawlers may later run as separate services on other machines/IPs.

## Decision
- One Go module, three binaries: `cmd/web`, `cmd/worker`, `cmd/fetcher`.
- Laravel Go for HTTP, Inertia (React + TypeScript), auth, policies, queues, workflows, broadcasting.
- Domain and core logic (`internal/domain`, `ingest`, `ai`, `rank`, `rules`, `policy`) do not import Laravel Go. `app/` and `cmd/` adapt them to the framework.

## Consequences
+ One language, shared types for signals, rules and items across app and workers.
+ Framework risk is limited to the web/glue layer.
+ Fetcher can be deployed separately without code changes.
− Some duplication between framework models and domain structs (mapping code in `store/`).
− Things Laravel Go doesn't have (billing, LLM SDKs, an SMTP mailer) we add from packages or build ourselves. Its scheduler and pgvector support turned out to be built in (checked with v0.3.0).
− Laravel Go is a 0.x beta (v0.3.0 at setup); breaking changes before 1.0 are expected.
