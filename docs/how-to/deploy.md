# Deploy

NewsGeister runs on one Linux VM with Docker: every process in its own container from one image, PostgreSQL next to it, Caddy in front for HTTPS (`deploy/compose.yml`; why this shape: ADR 0010). The product owner's list of what to set up by hand, in order, is `docs/how-to/launch.md`; this page is the reference for each step.

## What it needs

- **A VM in the EU** with Docker Engine and the Compose plugin (`docker compose version` ≥ 2.24, for `!override` and `depends_on … service_completed_successfully`).
  - **Size.** The load check ran this stack on 4 vCPUs and 15 GB of memory with 2,000 sources, 1.5 M items and 5,000 people (`docs/planning/results/phase-08b-operations.md`). Start there: 4 vCPUs, 16 GB, 160 GB of SSD.
  - The database of that size is about 15 GB (19 GB once the stats rollup has caught up on 3 months); the image is about 370 MB.
  - Any provider that sells such a VM in the EU will do. Hetzner Cloud (CCX23 or CPX41, Falkenstein, Nuremberg or Helsinki) is one example; nothing here depends on it.
- **A DNS name** (`APP_DOMAIN`) with A/AAAA records pointing at the VM, and ports 80 and 443 open to the internet. Caddy needs both for its certificates.
- **Two S3-compatible buckets in the EU, on another provider or at least another location than the VM.** One holds the files (raw article pages, data exports); the other holds the backups, with credentials of its own (`docs/how-to/backups.md`).
- **A mail provider** with an API driver and webhooks (`docs/how-to/mail.md`).

## Build the image

```shell
make image                                   # docker build -t newsgeister:dev .
docker build -t newsgeister:2026-12-12 --build-arg APP_VERSION=2026-12-12 .
```

- **`APP_VERSION`** is the release name the error tracker groups errors by (`docs/how-to/monitoring.md`); use the date or the commit.
- **Where to build.** Build on the VM, or build elsewhere and push the image to a registry the VM can pull from. Then set `NEWSGEISTER_IMAGE` in `deploy/.env` to the image's name and tag.
- **Behind a proxy that intercepts TLS** (some CI runners and sandboxes), give the build its CA:

  ```shell
  docker build --secret id=ca,src=/path/to/ca.crt -t newsgeister:… .
  ```

  The CA is used for `npm ci`, `go mod download` and `apk add` only, and is not left in the image.

What's in the image:

- one static binary, `/usr/local/bin/web`, with `worker`, `fetcher` and `eval` as symlinks to it (started under any other name it exits with status 2);
- `age-keygen`, for the backup keys (below);
- the built assets in `/app/public`;
- the PostgreSQL 17 client tools for the backups.

It runs as uid 10001 on a read-only file system, with `/app/storage` as its one volume.

## Configure

On the VM, next to a checkout of `deploy/` (or just its files: `compose.yml`, `Caddyfile`, `env.production.example`, `backup.env.example`):

```shell
cp deploy/env.production.example deploy/.env
cp deploy/backup.env.example deploy/backup.env      # the backup bucket's credentials: the scheduler's alone
chmod 600 deploy/.env deploy/backup.env
```

Then replace every `REPLACE` value. The comments in the file point to the page for each block. Keys to make:

```shell
echo "base64:$(openssl rand -base64 32)"   # APP_KEY: 32 bytes
openssl rand -base64 32                    # EMAIL_HMAC_KEY: at least 32 bytes, not APP_KEY
openssl rand -hex 24                       # METRICS_TOKEN: at least 24 characters
openssl rand -hex 16                       # POSTGRES_PASSWORD: at least 16 characters (also in DATABASE_URL)
```

Production refuses to start, and `app:doctor` refuses, a value still holding `REPLACE`, the example's `APP_KEY` (or any written in the repository), keys shorter than above, and an `EMAIL_HMAC_KEY` that is `APP_KEY`, as written or decoded.

Two things never change after launch:

- **`EMAIL_HMAC_KEY`:** the invite opt-outs and the bounce list are kept under it;
- **`APP_KEY`:** it encrypts the sessions and the queued mail. Rotating it signs everyone out.

**The restore test's key.** The weekly restore test decrypts the latest backup with an age key that lives on the VM (`docs/how-to/backups.md`). Compose mounts it as a secret into the scheduler alone; it must be readable by the app's user. Make it with the image (or the age CLI, `age-keygen` ≥ 1.3):

```shell
mkdir -p deploy/secrets
docker run --rm --entrypoint age-keygen "$NEWSGEISTER_IMAGE" > deploy/secrets/backup-restore-test.key   # prints its public key
sudo chown 10001 deploy/secrets/backup-restore-test.key
sudo chmod 400 deploy/secrets/backup-restore-test.key
```

Put its public key, and the operator's (made the same way on your own machine), into `BACKUP_AGE_RECIPIENTS`.

**The restore test's disk.** The test restores the newest backup into a second database next to the live one, so the database's volume needs free room of about 3 times the last backup's size (a 1 GB backup restores to roughly 3 GB with its indexes). The scheduler checks this before each test (it sees the volume read-only) and skips the test, as a failure the admins are told about, when there isn't room. The 160 GB disk above leaves room for years at the load check's size.

**Check the configuration before it goes live.** Run the doctor in the scheduler's container: it is the one that holds every setting, the backup credentials and the restore test's key included.

```shell
cd deploy
docker compose up -d postgres
docker compose run --rm --no-deps scheduler web app:doctor
```

`app:doctor` checks everything production needs, and changes nothing:

- **Offline:** the environment, the URL, the keys (placeholders, length, the repository's), every value still holding `REPLACE`, the mailer and its webhook secrets, the backups and their key, the error-tracking DSNs and the metrics address.
- **Online:** that the database answers, each bucket (a read of an object that doesn't exist), and that the restore test's key matches one of the backup recipients.

Before the first deploy no migration has run: the doctor notes that, and it isn't a problem. After the deploy (below), `app:doctor --require-migrated` makes a pending migration a problem.

It prints each problem with what to do, then notes that aren't problems (billing off, no error tracking, pending migrations). It exits 1 on any problem. `--offline` skips the online checks; `--env-file=A,B` checks those files instead of the environment, later ones winning. CI checks `deploy/env.production.example` with `deploy/backup.env.example`: as committed it must fail, and filled in with throwaway values made for the run it must pass.

## Start

```shell
cd deploy
docker compose up -d --wait
```

`--wait` returns once every service is running and the web service answers `/ready`. What happens:

1. **postgres** starts and becomes healthy.
2. **migrate** runs `web migrate --force` once and exits. Every app service waits for it to succeed; a failed migration stops the deploy there.
3. **The app processes** start: web, the workers, the fetcher and the scheduler.
4. **caddy** starts once web is healthy and gets its certificate.

Then:

- `https://APP_DOMAIN/up` answers 200 `OK` (the process is alive);
- `/ready` answers 200 `Ready.` (the database answers and every migration has run) or 503 `Not ready.`; the log says why. It keeps its answer for 2 seconds;
- `docker compose run --rm --no-deps scheduler web app:doctor --require-migrated` reports no problem.

**The first admin:** sign up on the site, follow the link in the verification email, then:

```shell
docker compose exec web web users:make-admin <handle>
```

## The processes

| Service | Command | Queues | Concurrency | `GOMEMLIMIT` |
| --- | --- | --- | --- | --- |
| `web` | `web` | (serves HTTP on 8000) | `DB_MAX_CONNECTIONS=40` | 1 GiB |
| `worker-mail` | `worker --queue=mail` | mail (sign-up, resets, invites, bounces) | 2 | 256 MiB |
| `worker-privacy` | `worker --queue=privacy` | data exports, account deletions | 1 | 256 MiB |
| `worker-billing-digest` | `worker --queue=billing,digest` | billing, the morning digests | 2 | 256 MiB |
| `worker-ingest` | `worker --queue=discovery,reading,default` | source discovery, article fetches, expander assistant drafts | 4 | 256 MiB |
| `worker-images` | `worker --queue=images` | article pictures: fetch, scale, store (one decode at a time, `IMAGES_DECODERS`) | 2 | 384 MiB |
| `worker-scoring` | `worker --queue=enrich-preview,enrich,summaries,labels,shadow` | scoring, embeddings, summaries, labels | 2 | 512 MiB |
| `worker-agent` | `worker agent` | the agent's answers | (its own) | 256 MiB |
| `fetcher` | `fetcher` | (polls the feeds) | | 512 MiB |
| `scheduler` | `web schedule:work` | (queues the digests, backups, checks) | exactly one | 512 MiB |
| `caddy` | | (HTTPS, the only published ports) | | |
| `laya` | profile `laya` | (the self-hosted scorer, ADR 0007) | | |

- **Why groups.** Each group has its own backlog: a burst of scoring never delays a password reset, and a slow digest morning doesn't hold up ingest. The `/admin` overview warns per queue when its oldest job waits too long (`docs/how-to/admin.md`).
- **Every process exposes its metrics** on port 9090 inside the compose network (`docs/how-to/monitoring.md`).
- **Memory and garbage collection.** `GOMEMLIMIT` is a soft limit: the Go runtime collects harder as a process approaches it, rather than growing. `GOGC` sets how much garbage may grow between collections.
  - web runs with `GOGC=400` (`WEB_GOGC`) and a 1 GiB limit (`WEB_GOMEMLIMIT`): fewer collections while it ranks streams, with the limit as the backstop. The other processes keep Go's defaults.
  - The load check measured both (`docs/planning/results/phase-08b-operations.md`, "GOGC and GOMEMLIMIT").
  - worker-images: one decode at a time takes at most 192 MiB (refused above, before decoding); measured, the largest accepted pictures peak at 171 MiB of heap and 199 MiB resident (bench process included). With the process itself (about 70 MiB resident) and the second job's download (10 MiB at most) that stays under 384 MiB. More decoders (`IMAGES_DECODERS`) need about 200 MiB more each.
- **The database's connections.** web uses up to 40 (`DB_MAX_CONNECTIONS`); every other process uses Laravel Go's default of 10, so the stack stays far below PostgreSQL's `max_connections=200`.

PostgreSQL's memory:

- `POSTGRES_SHARED_BUFFERS` (default 1 GB) and `POSTGRES_EFFECTIVE_CACHE_SIZE` (default 3 GB) are set in `deploy/.env`.
- On a 16 GB VM, 4 GB and 10 GB are a good start.

## Logs

The app writes one JSON object per line to stdout (`LOG_FORMAT=json`): addresses become `[address]`, and keys and tokens become `[secret]` (`internal/redact`). Docker hands the lines to journald (`LOG_DRIVER=journald`, the default).

**Keep them for 14 days, no longer** (`domain.RetainLogs`, quoted in the privacy policy). In `/etc/systemd/journald.conf`:

```ini
[Journal]
Storage=persistent
MaxRetentionSec=14day
```

Then `sudo systemctl restart systemd-journald`. Read them with:

```shell
docker compose logs -f web worker-mail
journalctl CONTAINER_TAG=newsgeister-web-1 --since "1 hour ago" -o cat | jq .
```

On a host without journald, `LOG_DRIVER=json-file` works too. Docker then keeps the logs until the container is removed: rotate them (`max-size`, `max-file` in the daemon's `log-opts`) to stay inside 14 days.

## Updating

1. Build or pull the new image and set `NEWSGEISTER_IMAGE` to its tag.
2. Run `docker compose run --rm --no-deps scheduler web app:doctor` with the new image (new settings may be required; the new release's migrations are noted as pending).
3. Run `docker compose up -d --wait`. migrate runs first, then the changed services restart.
4. Run `docker compose run --rm --no-deps scheduler web app:doctor --require-migrated`.

**web restarts with a gap of a few seconds** (ADR 0010); Caddy answers 502 meanwhile. Deploy when the site is quiet, not at 7:00 when the digests go out.

**Rolling back:** set `NEWSGEISTER_IMAGE` to the previous tag and run `docker compose up -d --wait`. Migrations are not rolled back, so every migration must leave the schema usable by the previous release:

- add columns as nullable or with a default; drop a column only in the release after the code stopped using it;
- rename by adding the new column, writing both, then dropping the old one in a later release;
- never edit a migration that has run in production; add a new one.

**Large indexes.** `CREATE INDEX` in a migration blocks writes to its table while it builds. `CONCURRENTLY` can't run inside the migration's transaction (`docs/how-to/admin.md` explains why). For a big table:

1. Build the index by hand first:

   ```shell
   docker compose exec postgres psql -U newsgeister -c "create index concurrently if not exists … on …"
   ```

2. Then write the migration with `create index if not exists`, so it finds the index and does nothing.

## Uptime and alerts

- **External uptime check.** Point an outside service at `https://APP_DOMAIN/up` every minute and alert after two failures (`docs/how-to/monitoring.md` has the details and an EU option).
- **`monitor:check`.** The scheduler runs it every 5 minutes: it emails the admins when an `/admin` overview warning starts and when it clears.

## Laya

`COMPOSE_PROFILES=laya` in `deploy/.env` adds the self-hosted decision model (ADR 0007), built from its pinned source. Its first start downloads the model weights into the `laya_models` volume. After that, `LAYA_HF_OFFLINE=1` keeps it offline. Without the profile, set `LAYA_URL` to wherever Laya runs, or leave scoring to the LLM scorer (`docs/how-to/scoring.md`).

## Troubleshooting

| Symptom | Look at |
| --- | --- |
| `up --wait` fails at migrate | `docker compose logs migrate`: the failing migration and why. Nothing else started. |
| web never becomes healthy | `docker compose logs web`: a `config: …` line names the setting. `app:doctor` lists them all. |
| `/ready` answers 503 "Not ready." | The log line says why: the database doesn't answer, or migrations haven't run (an image newer than the database whose migrate failed or didn't run). |
| Caddy has no certificate | DNS must point at the VM and ports 80 and 443 must be open; `docker compose logs caddy`. |
| A worker restarts in a loop | `docker compose logs <service>`; `docker compose ps` shows the restart count. |
| The restore test can't read its key | The key file must belong to uid 10001 (above). |
| The restore test is skipped: "not enough free disk" | The database's volume has less than 3 times the last backup free (above). Grow the disk; the admins get the warning until a test passes. |
| A binary exits with status 2: "isn't one of this program's names" | The container was started under a name other than `web`, `worker`, `fetcher` or `eval`; check the service's `command`. |
| Everything is slow for some minutes after the VM or postgres restarted | The database's pages aren't in memory yet. The load check measured it: right after a restart, stream pages took seconds and some requests failed; with the prewarm below and about 20 minutes of traffic it was back to normal. Restart postgres in a quiet hour, or warm it first: `docker compose exec postgres psql -U newsgeister -c "create extension if not exists pg_prewarm"`, then `select pg_prewarm(oid) from pg_class where relname in ('items', 'item_enrichments', 'subscriptions', 'votes')` (about 2 minutes). Restarting web or the workers doesn't do this. |
