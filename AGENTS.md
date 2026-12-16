# NewsGeister

A news and feed aggregator with a social layer, built as a full-stack Laravel for Go application with an Inertia + React + TypeScript frontend built from the NewsGeister design system (`resources/design-system/`).

## Project rules

- Read `docs/architecture.md` before larger changes (§4.1 package layout, §9 data model). Where it differs from the Laravel Go template conventions below (e.g. `internal/`, `store/` repositories), the architecture wins.
- Nothing under `internal/` may import Laravel Go (`go.laravel.com`), directly or through app packages such as `app/models` (ADR 0001). The root packages (`handlers/`, `jobs/`, `commands/`, …) adapt `internal/` to the framework. `make lint` and CI check this with `scripts/check-internal-imports.sh`.
- Prefer existing packages over our own code: an official Laravel Go package first (e.g. the framework's auth and social login), then a well-used, maintained community package, and our own code only when neither fits. Note why when writing our own; a notable choice gets an ADR.
- UI: build every screen from the NewsGeister design system in `resources/design-system/` (read its `README.md` first, then the component READMEs in `components/*/README.md` and `api/`). Components come from `resources/design-system/components/src`, every colour, space, radius and type style from `tokens.css` / `tokens.json` (CSS variables and type classes). No hex values, font sizes or pixel radii in screens, no second accent, no shadows besides the design system's own (`focus-ring`, `mark-gap`, the button ledge `raise`); don't style screens with Tailwind colour or spacing utilities. Keep the design system files unchanged (they are the source of truth); when no component fits, compose from existing ones, and if a new component is unavoidable, build it in the same style in `resources/js/components/` and list it in the phase result file for review.
- Every new component (design system or our own) must be added to the component library page `/dev/components` (`resources/js/pages/Dev/Components.tsx`, local only; `make components`). Import design system components from `@ds`; our own components keep their CSS in `resources/css/components.css` with tokens only.
- The design system's README predates the privacy model: friends never influence ranking and reading is private (ADR 0006, `docs/planning/design-changes.md`). For visuals the design system wins; for behaviour and content the architecture and design-changes docs win.
- Docs: write concise how-to and troubleshooting docs in `docs/` (`docs/how-to/`, `docs/troubleshooting.md`). Planning goes in `docs/planning/`, architecture decisions in `docs/adr/`.
- Reviews: every code review also checks the change against `docs/policies.md` with the `check-policies` skill and reports failed policies as findings. New lessons from reviews become new questions there.
- Git: Conventional Commits (`feat:`, `fix:`, `docs:`, `build:`, `ci:`, `chore:` …). A PR or merge description concisely describes only what that branch contains.

## Project Layout

- `bootstrap/app.go` — Application options (`bootstrap.Options()`), routes, middleware, database drivers, migrations, seeders, commands, schedule, listeners, jobs, and services.
- `routes/` — Route definitions (`web.go`, `api.go`, `channels.go`).
- `handlers/` — Request handler packages organized by resource.
- `models/` — Database models (and `CurrentUser`).
- `services/` — Application services built in `services.New` and accessed via `services.From(ctx)`.
- `commands/` — Console commands and scheduled tasks.
- `jobs/` — Queued jobs.
- `events/` & `listeners/` — Application events and listeners.
- `database/` — Migrations, seeders, and factories.
- `resources/js/pages/` — Inertia React page components.
- `tests/feature/` — Feature and direct component tests using `tests.New(t)`.
- `cmd/` — Binaries: `web` (serves), `worker` (`queue:work`), `fetcher` (`fetcher:run`), `eval` (`eval:run`). Thin entries into the same app; `main.go` at the root is the web entry the `laravel` CLI builds.
- `internal/` — Framework-free domain and core logic (`domain`, `ingest`, `ai`, `ai/decide`, `rank`, `rules`, `policy`, `evals`, `store`).
- `docker-compose.yml`, `Makefile` — Local services (Postgres + pgvector, MinIO, Mailpit) and developer commands (`make help`).

## Commands

- Start services: `make start` (needed by the tests; host ports are set in `.env`)
- Run tests: `go test ./...` (filter by name, e.g. `go test ./tests/feature -run Posts`)
- Run app commands: `laravel <command>` (e.g. `laravel route:list`, `laravel list`, `laravel migrate`), or `go run . <command>` if the `laravel` CLI is not installed
- Vet Go: `go vet ./...`
- Format Go: `gofmt -w .`
- Typecheck frontend: `npm run types:check`
- Lint/format frontend: `npm run check` / `npm run check:fix`
- Build frontend assets: `npm run build` (or `npm run build:ssr` for SSR)

## Conventions

- Check the installed framework docs first. Never guess Laravel for Go APIs from Laravel PHP or other Go frameworks—use the `writing-laravel-go-apps` skill to locate and read the exact Markdown docs for the installed `go.laravel.com` version.
- Check sibling files before adding new code and match the application's existing patterns. Be disciplined about creating new folders—organize cleanly by domain, keep a model's authorization policy alongside the model (or in `policies/` if the project uses one), and group small sets of events or listeners together rather than splitting every type into its own file.
- Keep handlers lean and resource-oriented, using standard CRUD actions (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`). When an operation doesn't fit those verbs, create a focused sub-resource handler package rather than adding custom verb functions to an existing resource.
- Write expressive, direct, idiomatic Go. Favor clear domain names, short cohesive functions, and shallow structure over layers of indirection (no speculative repositories or abstract wrappers). Use comments sparingly—only for a non-obvious *why*, never to narrate what the code does.
- Keep tests straightforward and focused on app behavior. Write HTTP feature tests (`client.Get`, `client.Post`, etc.) with subsystem fakes (`queuetest.New`, `mailtest.New`, etc.), and test jobs, listeners, and scheduled logic directly in their own test files. Verify changes with real tests rather than throwaway scripts, and do not test framework behavior itself.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas (`.claude/skills` links to the same directory for Claude Code):

- `writing-laravel-go-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Go style.
- `database-and-models` — Models, queries, relationships, forward-only migrations, schema builder, and factories.
- `validation-and-input` — Typed request bodies (`r.Validate`), query structs (`r.Query`), `validation.For` rules, and custom rules.
- `auth-and-authorization` — Session/request authentication, `models.CurrentUser`, `auth.Ability` policies, and permission checks.
- `queues-and-workflows` — Queued jobs, durable workflows, events, listeners, and scheduled tasks.
- `testing-laravel-go-apps` — Writing feature tests, database/factory/seeder setup, faking subsystems, and testing jobs and scheduled code directly.
- `inertia-frontend` — Building Inertia v3 + React + TypeScript pages, forms, shared props, and Vite Plus assets.
- `check-policies` — Checking a change against `docs/policies.md`; part of every code review, or on its own when asked to "check policies".
- `upgrading-laravel-go` — Upgrading `go.laravel.com` to the latest release and applying applicable changes from the bundled `docs/upgrade.md`.
