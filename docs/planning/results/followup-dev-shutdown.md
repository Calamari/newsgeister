# Follow-up: Ctrl+C on `make dev` and the 404 at `localhost:8010`

Two reports from the product owner: Ctrl+C on `make dev` sometimes took minutes to return (it hung after air's `see you again~` and concurrently's `Sending SIGTERM to other processes..`), and `http://localhost:8010` once showed a 404.

## How it was measured

Linux sandbox, Postgres/MinIO/Mailpit in docker, a temporary `.env` with `SERVER_PORT=8010` and `APP_URL=http://localhost:8010` (restored afterwards). `make dev` ran on a terminal of its own (`script`), and Ctrl+C was SIGINT to the process group of `make`, as a terminal sends it. One trap on the way: a shell without job control starts background jobs with SIGINT ignored, and bash and make then keep ignoring it, so the first measurements were wrong. The scripts below use `set -m`. A job in flight was an `items.image` job whose first query waits on a lock on `item_images` until its 1-minute timeout (item 0, so it fetches nothing when it runs).

## Root cause 1: the queue worker outlives air, and concurrently waits for it

The chain is: `make` → `scripts/run.sh` → `npm run dev` → `concurrently` → `npm run dev:queue` → `go run` → air → `/bin/sh -c scripts/workers.sh …` → bash → `worker` and `worker agent`. Air starts that `sh` in a process group of its own, so the terminal's Ctrl+C reaches only air and the processes above it.

1. **`scripts/workers.sh` died at the first SIGINT.** On Ctrl+C, air sends SIGINT to its group. Bash sat in `wait -n` with no trap and died at once. `sh` followed it, so air took the process for stopped. The workers got the same SIGINT and, as `queue:work` does, finished their running jobs. `queue:work` runs jobs on a context without cancellation and waits for them with no limit other than each job's own `Timeout` (1 to 15 minutes here: `items.enrich` 5 min, `items.label` 10, `stats.rollup` 15). Because air thought the process had stopped, it never sent its SIGKILL.
2. **Air gives up after 5 s anyway.** air 1.67.4's `stopBin` waits at most 5 s for its kill function, then exits. `kill_delay = "20s"` meant that the SIGKILL, due after 20 s, never came: any server or worker still busy after 5 s was left behind. The web server stops within 20 s (`SERVER_SHUTDOWN_TIMEOUT`), and its listener closes at once.
3. **The orphan holds the pipe.** The worker inherited the stdout of `npm run dev:queue`, a pipe to concurrently. concurrently waits for each command's `close` event (process exited and pipes closed), so it, and with it `make`, waited until the orphan's job ended. That was the hang after `see you again~`.

Before, with a job in flight (`make dev-stop-check` with the old `.air.toml` and `workers.sh`): **59.2 s** (60.1 s in a second run; the job's 1-minute timeout; minutes for the longer jobs). 8 s after Ctrl+C:

```
  PID  PGID  PPID ELAPSED STAT CMD
15314 15314     1   00:21 Ss   script -qfec make dev /dev/null
15315 15315 15314   00:21 Ss+  make dev
15333 15315 15322   00:21 S+   sh -c concurrently --kill-others --names server,queue,vite …
15334 15315 15333   00:21 Sl+  node …/concurrently --kill-others --names server,queue,vite …
15854 15852     1   00:14 Sl   storage/framework/air-queue/worker      <- orphan, still on its job
GET http://127.0.0.1:8010/ -> 000 (connection refused)
```

Air had printed `see you again~` and was gone; the log then showed `Waiting for 1 running job to finish.` after air's goodbye. Idle (no job in flight), `make dev` already returned in 0.2 s. `npm run dev:queue` on its own returned at once but left the worker running in the background, and `make worker` cut the job at once: bash's `kill 0` sent SIGTERM, a second signal, which the framework takes as "stop now".

### Fix

- `.air.toml`: `kill_delay = "4s"` (was 20 s), under air's 5 s limit, with a comment on why. It is the same file for the server and the queue (`dev:queue` reads `.air.toml` and overrides only the paths).
- `scripts/workers.sh` traps INT and TERM and stays until both workers are gone, so air sees when they really stopped and its SIGKILL to the group reaches them. It doesn't send the signal on: the workers get it themselves from the group, and a second signal would end a job without a grace period. For `make worker`, which has no air, it kills the workers after `WORKER_STOP_GRACE` seconds (10).
- `scripts/run.sh` needed no change: bash waits for its foreground child and then ends with it. `concurrently` flags weren't needed either: once nothing outlives air, `--kill-others` ends the run. `--kill-timeout` would not have helped, because it kills the command's process tree, and an orphan has left that tree.

After (same check, new files):

| Run, job in flight | Before | After |
| --- | --- | --- |
| `make dev` | 59.2 s, orphan worker, make waits | **0.2 s**, nothing left |
| `make dev`, idle | 0.2 s | 0.2 s |
| `npm run dev:queue` (air alone) | 0.05 s, worker left running its job | **4.0 s** (kill_delay), nothing left |
| `make worker` | 0.05 s, job cut by `kill 0` | **10.2 s** (grace), nothing left |
| `make dev`, Ctrl+C during air's first build | (not measured) | 6.0 s, nothing left |

In `make dev`, Vite exits at once, and `concurrently --kill-others` sends SIGTERM to the other trees. For the workers that is a second signal, so the job usually stops right away rather than after 4 s.

### The cut-off job runs again

A cut-off job keeps its row in `jobs` (`attempts=1`, `reserved_at` set). Once the 60 s lease lapsed, `go run ./cmd/worker --queue=images --stop-when-empty` ran it again. The worker logged `the worker running this job stopped before it finished, which counts as an error` and `items.image 6.8ms`; the row was gone and `failed_jobs` stayed empty. Checked after `npm run dev:queue` and after `make worker`. That is the same for every job with `RetryFor` or `Tries` ≥ 2: all scoring, labelling, picture, ingest, digest-send, billing, privacy, bounce and invite jobs.

Jobs with one attempt fail instead ("attempted more than its 1 Tries allow", checked with `stats.rollup`). Two of them meant to retry: `sources.discover` (`MaxErrors: 2`, a backoff) and `users.taste` (`MaxErrors: 3`, two backoffs). `Tries` defaults to 1, so their `MaxErrors` and `Backoff` were dead settings, after an error too. They now set `Tries: 2` and `Tries: 3`, and `queues/queues_test.go` fails for any job that sets `Backoff` or `MaxErrors` without `Tries` or `RetryFor`. Left as they are, on purpose: `agent.reply` (one try: the person is waiting and can send again; `Failed` writes the notice), `billing.check` (daily), and the scheduled clean-ups and roll-ups without options, which run again at their next time.

Two side findings for the owner, unchanged: a cut-off `items.enrich`, `items.label` or other job using `withItemLock` keeps the item's cache lock for 10 minutes. Its rerun after the lease then drops itself as a duplicate, and the item waits for the sweeper (`items.sweep`). `make scoring` (`sh -c '… & … & wait'`) has the same pattern that `workers.sh` had.

## Root cause 2: the 404

Nothing in our stack answers 404 at `/` on the server's port:

- **The root route** answers 200 in every state tried: with Vite running, with `public/hot` pointing at a dead Vite, without `public/build`, with `INERTIA_SSR=true` (SSR through Vite's `/__inertia_ssr`; a failing SSR falls back to the browser, it never gives 404). The only 404s in the app are the fallback route and `/admin` for non-admins.
- **Air's proxy** is off (`[proxy]` isn't in `.air.toml`; air's default is off).
- **Port mismatch:** `.air.toml` has no port. The server listens on `SERVER_PORT` (`Server running at http://127.0.0.1:8010`), and the Vite plugin only prints `APP_URL`. With `APP_URL=…:8010` and no `SERVER_PORT`, 8010 refuses the connection; it does not answer 404.
- **A leftover process:** the orphan of root cause 1 is a queue worker and listens on nothing (`METRICS_ADDR` is empty by default; the metrics endpoint would answer 404 on `/`, but on its own port). During the hang, 8010 refused connections (above). The web server closes its listener on the first signal.

What does answer 404:

1. **Vite's own address.** `http://localhost:5173/`, the `Local:` line that Vite prints first, answers **404** with the "Laravel Vite" page: "This is the Vite development server… APP_URL: http://localhost:8010". The page names 8010, so it is easy to read as "8010 showed a 404". Measured: `http://localhost:5173/ -> 404`, `http://localhost:8010/ -> 200`.
2. **Another program on `[::1]:8010`** (likely on the owner's machine, not reproducible here because the sandbox has no IPv6). Our server listens on `127.0.0.1` only (the framework's default `SERVER_HOST`). Browsers and curl try `localhost` on `::1` first and fall back to 127.0.0.1 only when ::1 refuses. Another dev server, a container or a stale process there answers instead of the app.

### Fix

`make dev` now runs `scripts/dev-preflight.sh` first. It stops with the reason, naming the process with `lsof` or `ss`, when:

- a server or worker of an earlier `make dev` from this checkout is still running (`storage/framework/air*/`);
- something already listens on `SERVER_PORT` on 127.0.0.1 or on ::1.

It also prints a note when `APP_URL` is on another port than `SERVER_PORT`. Checked by hand: a leftover `storage/framework/air/main` and a server on 127.0.0.1:8010 were each reported (exit 1), the port mismatch was noted, and a clean state passed. `docs/how-to/local-setup.md` ("Stopping `make dev`, and a 404 at the app's address") and `docs/troubleshooting.md` say to open `APP_URL`, not Vite's address.

## The check

`make dev-stop-check` (`scripts/dev-stop-check.sh`, Linux, after `make start`) runs `make dev` on its own terminal and puts the blocked `items.image` job (item 0) in flight. It then sends Ctrl+C and fails unless make returns within 15 s (`MAX_SECONDS`), no process of that terminal session is left, nothing listens on `SERVER_PORT` and the job is still queued, not failed. It removes the job and the lock afterwards. Before the fix it fails (59.2 s); after the fix it passes (0.2 s), with both `SERVER_PORT=8010` and the default `.env`. It holds a lock on `item_images` for a few seconds, so other picture jobs of the dev worker wait during the check. It isn't part of `make test`, since it starts the whole dev stack.

`make lint` and `make test` pass.

## What to check on your machine

1. Pull, then run `make dev-stop-check`. It should print `OK`. A `FAILED` names the processes left behind; please send that output.
2. If Ctrl+C on `make dev` still hangs after `see you again~`: in another terminal, run `ps -eo pid,ppid,etime,args | grep -E 'storage/framework|air|vite'` and send the output.
3. Leftovers from earlier runs: `make dev` now refuses to start while one is alive and prints the `kill` line. Without that, run `pgrep -af storage/framework/air`.
4. For the 404, while `make dev` runs:
   - `curl -sI http://127.0.0.1:8010/` (our server: expect 200).
   - `curl -gsI 'http://[::1]:8010/'`: anything but "connection refused" means another program is on ::1. `sudo ss -ltnp 'sport = :8010'` or `lsof -nP -iTCP:8010 -sTCP:LISTEN` names it.
   - Make sure the open tab is `APP_URL` (8010), not `localhost:5173`.
5. If you use the `laravel` CLI (`make dev` prefers `laravel dev` when it's installed): it wasn't available here, so its own process handling wasn't tested. `make dev-stop-check` covers it, since it runs `make dev`.
