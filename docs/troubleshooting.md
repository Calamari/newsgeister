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

`make stop` only knows processes started through `make dev`, `web`, `worker`, `fetcher` or `scoring` (their process groups are recorded in `storage/framework/pids/`). Stop anything else with Ctrl+C.
