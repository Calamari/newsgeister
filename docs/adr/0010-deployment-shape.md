# ADR 0010: The deployment shape

Status: accepted · 2026-12-12 (phase 8b)

## Context

NewsGeister launches on one EU Linux VM (`docs/planning/plan.md`). It runs several kinds of process from one Go code base: the web server, queue workers for ten queues, the fetcher, the scheduler, and optionally Laya. They share PostgreSQL, which also holds the queue, the cache and the sessions (ADR 0002). The hosting must stay provider-neutral: anything that runs Docker on Linux will do.

What the shape has to give:

- **One command to deploy.** Also one to roll back, and one to see what runs.
- **Isolation between workloads.** A backlog of scoring jobs must not delay a password reset, and a slow digest must not delay ingest.
- **Exactly one scheduler.** Two would run the nightly backup and the digests' queueing twice. `OnOneRunner` guards each task, but one process is simpler to reason about.
- **Migrations once per deploy, before the new code serves.**
- **HTTPS** with certificates that renew themselves.
- **Logs kept for 14 days** (`domain.RetainLogs`, which the privacy policy quotes) and no longer.
- **Room for the load.** The load check (`docs/planning/results/phase-08b-operations.md`) sizes it.

## Options

1. **Docker Compose with Caddy.** One image; every process its own service; Caddy terminates TLS. Docker restarts what dies, and its log driver keeps the logs.
2. **systemd units on the VM.** The binaries are copied to the host; each process is a unit; Caddy or nginx comes from the distribution. journald keeps the logs.
3. **A container platform** (Kubernetes, Nomad, a PaaS). Rolling deploys, autoscaling and health-based routing, at the cost of running the platform or depending on a provider.

## Decision

**Option 1: Docker Compose with Caddy** (`deploy/compose.yml`, `deploy/Caddyfile`, `Dockerfile`).

- **One image**, built by a multi-stage `Dockerfile`:
  - the assets (Node), one static Go binary (`CGO_ENABLED=0`, `-trimpath`) and Alpine with the PostgreSQL 17 client (`pg_dump`, `pg_restore`, `psql` for the backups);
  - `worker`, `fetcher` and `eval` are symlinks to the same binary, which picks its role from the name it was started as (`entry.Args`). Four binaries of about 190 MB each made a 1.4 GB image; one makes about 370 MB;
  - it runs as an unprivileged user (uid 10001) on a read-only root file system, with `/app/storage` as its one volume and `/tmp` as tmpfs.
- **One service per process group.** The groups are mail; billing and digest; ingest (discovery, reading, default); scoring (enrich-preview, enrich, summaries, labels, shadow); the agent; privacy (exports and deletions); the fetcher; and one scheduler. A group has its own concurrency and memory limit, and its backlog stays its own. `docs/how-to/deploy.md` has the table.
- **`migrate` is a one-off service.** It runs `web migrate --force` and exits; every app service `depends_on` its successful completion, so `docker compose up` migrates before any new process starts.
- **PostgreSQL is a service too**, `pgvector/pgvector:pg17` (the official `postgres:17` with the pgvector extension). Its data is in a named volume.
- **Caddy** gets and renews certificates by itself (Let's Encrypt over the HTTP-01 or TLS-ALPN challenge) and is the only service with published ports. The app trusts `X-Forwarded-*` from it (`TRUSTED_PROXIES='*'`, safe because nothing else can reach `web:8000`).
- **Logs go to journald** (`LOG_DRIVER`, default `journald`), whose `MaxRetentionSec=14day` enforces the 14 days; the app writes JSON lines with addresses and keys redacted.
- **Health:**
  - `/up` says the process is alive (a plain `OK`, without touching the database);
  - `/ready` checks the database and that the schema is current. The web service's healthcheck uses `/ready`, and Caddy starts only once web is healthy.

## Why not the others

- **systemd** would work, and its logs are journald's anyway. But:
  - the deploy would be "copy four binaries, the assets and a unit file per process, then restart them in order";
  - a rollback would be the same in reverse, with nothing to pin;
  - PostgreSQL and Caddy would come from the distribution, in whatever version it ships;
  - with Compose, the image *is* the release: one tag to deploy, keep and roll back to, and the same image runs in CI (the `image` job builds it, starts it against PostgreSQL and checks `/ready`).
- **A container platform** solves problems a single VM doesn't have yet: several hosts, autoscaling, zero-downtime rollouts. It costs a control plane to run or a provider to depend on. When one VM is no longer enough, the image and the process groups move over as they are: each service becomes a deployment.

## Consequences

- **A deploy restarts the changed services.** With one web container there is a gap of a few seconds while it restarts; Caddy answers 502 meanwhile. Accepted for launch. A second web container behind Caddy would remove it, and the app is ready for that (no local state besides `/app/storage`, which holds nothing the web process needs between requests).
- **The database runs on the same VM.** It shares CPU and memory with the app, and the VM's disk is its durability. Backups (`docs/how-to/backups.md`) go to object storage in another location. A managed PostgreSQL is a drop-in change of `DATABASE_URL` later.
- **Exactly one scheduler** is a property of the compose file. Running a second copy of the stack against the same database (for example a staging stack pointed at production by mistake) would run a second scheduler. `OnOneRunner` keeps each task to one run, so the damage is limited to the noise.
- **Resource limits are per process group:** `GOMEMLIMIT` per service, measured in the load check. Docker memory limits (`mem_limit`) are not set: one VM, and the OOM killer taking the database would be worse than a slow worker.
- **Provider-neutral.** Nothing depends on the VM's provider; DNS, object storage and the mail provider are configured by URL and key. `docs/how-to/deploy.md` names one example provider per item; any equivalent works.
