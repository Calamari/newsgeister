# NewsGeister

A news and feed aggregator with a social layer: personal ranked stream, AI summaries, Facts/Hype/AI signals, an agent that turns complaints into rules, and recommendations between friends.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Plan: [docs/planning/plan.md](docs/planning/plan.md)
- Decisions: [docs/adr/](docs/adr/)
- Design system: [resources/design-system/](resources/design-system/README.md)
- UI concepts: [docs/designs/](docs/designs/) (outdated in places, see [docs/planning/design-changes.md](docs/planning/design-changes.md))

## Getting started

Needs Docker. `make start` runs the app (migrated, reloading on changes) with Postgres + pgvector, MinIO and Mailpit, all in containers:

```shell
make start     # then open http://localhost:8004 (APP_PORT in .env)
make stop
```

| What | Address |
| --- | --- |
| App | http://localhost:8004 (`APP_PORT`) |
| Mailpit | http://localhost:8125 (`FORWARD_MAILPIT_DASHBOARD_PORT`). The app doesn't send to it yet: Laravel Go has no SMTP mailer, so mail such as verification links goes to the log (`make logs`). |
| MinIO console | http://localhost:9101, user `newsgeister`, password `newsgeister-secret` |

For `make test`, and to run the app on your machine with `make dev`, you also need Go 1.27+ (an older `go` downloads it automatically) and Node.js 22.18+.

`make help` lists all targets. Details: [docs/how-to/local-setup.md](docs/how-to/local-setup.md), problems: [docs/troubleshooting.md](docs/troubleshooting.md). Built on [Laravel Go](https://laravel.com/go) (v0.3.0); conventions for coding agents are in [AGENTS.md](AGENTS.md).
