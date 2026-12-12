# NewsGeister

A news and feed aggregator with a social layer: personal ranked stream, AI summaries, Facts/Hype/AI signals, an agent that turns complaints into rules, and recommendations between friends.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Plan: [docs/planning/plan.md](docs/planning/plan.md)
- Decisions: [docs/adr/](docs/adr/)
- Design system: [resources/design-system/](resources/design-system/README.md)
- UI concepts: [docs/designs/](docs/designs/) (outdated in places, see [docs/planning/design-changes.md](docs/planning/design-changes.md))

## Getting started

Needs Go 1.27+ (an older `go` downloads it automatically), Node.js 22.18+ and Docker.

```shell
make setup     # .env with an app key, npm packages
make start     # Postgres + pgvector (port 5436), MinIO, Mailpit
make migrate
make dev       # http://127.0.0.1:8000 with queue worker and Vite
make test
```

The web server listens on `127.0.0.1:8000`. To use another port, set `SERVER_PORT` (and `SERVER_HOST` for another address) in `.env`, and change `APP_URL` to match: links in emails, signed links and cookies are built from it.

```shell
SERVER_PORT=8010
APP_URL=http://localhost:8010
```

For one run, `go run ./cmd/web serve --port=8010` does the same. In the deployment (`deploy/`) the port stays 8000 inside the internal network: the `Dockerfile`, `deploy/Caddyfile` and the web health check in `deploy/compose.yml` all use it, so change all three together if you ever need to.

`make help` lists all targets. Details: [docs/how-to/local-setup.md](docs/how-to/local-setup.md), problems: [docs/troubleshooting.md](docs/troubleshooting.md). Built on [Laravel Go](https://laravel.com/go) (v0.3.0); conventions for coding agents are in [AGENTS.md](AGENTS.md).
