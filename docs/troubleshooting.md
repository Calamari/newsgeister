# Troubleshooting

## `go: go.mod requires go >= 1.27` or a toolchain download fails

Laravel Go needs Go 1.27+. `go.mod` pins `toolchain go1.27.5`, which an older go command downloads when `GOTOOLCHAIN` is `auto` (the default). If `go env GOTOOLCHAIN` says `local`, run `go env -w GOTOOLCHAIN=auto` or install Go 1.27 from https://go.dev/dl/. Behind a proxy, the download needs `proxy.golang.org` and `golang.org`.

## Port already in use when running `make start`

Another Postgres, MinIO or Mailpit is using the host port. Change the `FORWARD_*_PORT` value in `.env`, update the matching URL (`DATABASE_URL` for Postgres, `AWS_ENDPOINT` for MinIO), then `make start` again. Defaults: Postgres 5436, MinIO 9100/9101, Mailpit 1125/8125.

## Tests fail with a connection error

The tests need the Postgres container: run `make start`. They read `DATABASE_URL` from `.env` (or the environment) and create `newsgeister_test_N` copies, so the user needs permission to create databases (the compose user `postgres` has it).

## `laravel new --go` fails with `couldn't find https://github.com/laravel/go (HTTP 403)`

The CLI downloads the template as a release archive from github.com. Where only git access to GitHub is allowed (some sandboxes and proxies), clone the template instead: `git clone --depth 1 --branch v0.3.0 https://github.com/laravel/go`. This repo was created that way.

## `pull access denied for minio/minio`

The official MinIO images are no longer published on Docker Hub. `docker-compose.yml` uses `pgsty/minio`, a maintained community build of the same server.

## Emails don't show up in Mailpit

Laravel Go (v0.3.0) has no SMTP mailer; `MAIL_MAILER=log` writes emails to the app log. Mailpit needs a custom transport, which comes with the first email feature.

## `make stop` didn't stop a process

`make stop` only knows processes started through `make dev`, `web`, `worker`, `fetcher`, `scheduler` or `scoring` (their process groups are recorded in `storage/framework/pids/`). Stop anything else with Ctrl+C.

## The app stops at startup with `config: AWS_BUCKET is required` or `RAW_HTML_DISK is set to …`

Article HTML goes to the disk `RAW_HTML_DISK` names (default `s3`), and the app refuses to start when that disk doesn't exist, rather than failing every item later. The `s3` disk exists only when `AWS_BUCKET` is set: copy the `AWS_*` lines from `.env.example` (MinIO locally), or point `RAW_HTML_DISK` at another disk such as `local`. The tests use a faked `local` disk and need neither.

## Raw HTML uploads fail with `InvalidAccessKeyId` or `SignatureDoesNotMatch`

Variables in your shell win over `.env`. Some sandboxes and CI runners export `AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY` (for example with the value `proxy-injected`), which then replace the MinIO keys from `.env`. Run the app without them: `env -u AWS_ACCESS_KEY_ID -u AWS_SECRET_ACCESS_KEY make worker`, or unset them in that shell.

## Every feed fails with `prohibited IP address` or a connection error behind a proxy

Feed and article requests ignore `HTTPS_PROXY` / `HTTP_PROXY`: through a proxy, the address of the target would never be checked, and a feed could point us at internal services. Where the internet is only reachable through a proxy (some sandboxes and corporate networks), set it for ingest explicitly, e.g. `INGEST_HTTP_PROXY=$HTTPS_PROXY` in that shell or in `.env`. Each target host is then resolved and checked before the request goes to the proxy, so private addresses stay refused.

## A source is `failing` with `disallowed by robots.txt`

The site's robots.txt forbids `NewsGeisterBot` (or all bots) the feed URL; we respect that. A robots.txt that answers 5xx counts as "disallow everything" for 10 minutes. Check with `curl -A NewsGeisterBot https://host/robots.txt`. If the site really disallows the feed, remove the source (see `docs/how-to/ingest.md`); don't work around it.

## A source is `failing` with `HTTP 403 Forbidden` or items fail with it

The site blocks our requests, usually bot protection that dislikes unknown user agents or data-centre addresses. robots.txt may still allow us. Nothing to fix in code: keep the source paused or remove it, or ask the publisher. Don't fake a browser user agent.

## Items stay `discovered` for a long time

The worker isn't running (`make worker`), or many items share one host: per host all workers together fetch one page at a time with a 2 s gap, and jobs for a busy host put themselves back on the queue with a random delay. After the first fetch of all seed feeds (about 1,000 items) the backlog takes a while to clear; `--concurrency=8` helps across hosts, not within one.

## `/admin/sources` answers 404

`ADMIN_USER` and `ADMIN_PASSWORD` must both be set in `.env` (and the web process restarted). The browser then asks for them.

## `/dev/components` answers 404

The component library only exists with `APP_ENV=local`. `make components` checks this and prints the URL.

## A feed's items all fail with `parse feed` or the source fails with it

The URL no longer serves RSS or Atom (often an HTML page after a redesign). Open it in a browser, find the new feed URL, and update the seed file or the source row.
