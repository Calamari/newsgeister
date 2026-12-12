#!/usr/bin/env bash
# Usage: scripts/dev-stop-check.sh   (make dev-stop-check; Linux, needs `make start`)
#
# Checks that Ctrl+C ends `make dev` quickly and completely. It starts
# `make dev` on a terminal of its own (`script`), waits for the server and
# the workers, queues a job that can't finish (a lock on item_images holds
# its first query; item 0 doesn't exist, so it fetches nothing when it runs),
# then sends SIGINT to the foreground process group, as Ctrl+C does. It
# fails unless make returns within MAX_SECONDS (15), no process of that
# terminal session is left, nothing listens on SERVER_PORT any more, and the
# cut-off job is still queued, not failed: the next worker runs it again
# once its reservation lapses (a minute). Output: storage/framework/dev-stop-check.log.
set -euo pipefail
cd "$(dirname "$0")/.."

max=${MAX_SECONDS:-15}
port=$(sed -n 's/^SERVER_PORT=//p' .env 2>/dev/null | tail -1)
port=${port:-8000}
log=storage/framework/dev-stop-check.log
app=dev-stop-check

psql() { docker compose exec -T postgres psql -U postgres -v ON_ERROR_STOP=1 -Atq newsgeister "$@"; }
listening() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
session() { ps -eo pid=,sid=,stat=,args= | awk -v s="$1" '$2 == s && $3 !~ /^Z/'; }

if listening "$port"; then
	echo "Port $port is in use already; stop what listens there first (lsof -i :$port)."
	exit 1
fi

job=
make=
cleanup() {
	[ -n "$make" ] && session "$make" | awk '{print $1}' | xargs -r kill -KILL 2>/dev/null
	psql -c "select pg_terminate_backend(pid) from pg_stat_activity where application_name = '$app'" >/dev/null || true
	[ -n "$job" ] && psql -c "delete from jobs where id = $job" >/dev/null || true
}
trap cleanup EXIT

# Job control, so that the background job doesn't ignore SIGINT (a shell
# without it starts background jobs with SIGINT ignored, and a program that
# starts with it ignored keeps ignoring it: no Ctrl+C test at all).
set -m
script -qfec "make dev" /dev/null </dev/null >"$log" 2>&1 &
terminal=$!
set +m
for _ in $(seq 1 50); do
	make=$(pgrep -P "$terminal" -x make || true)
	[ -n "$make" ] && break
	sleep 0.1
done
[ -n "$make" ] || { echo "make dev didn't start; see $log"; exit 1; }

echo "Waiting for make dev (a first build takes a minute or two)..."
for _ in $(seq 1 ${START_SECONDS:-300}); do
	grep -q 'Server running at' "$log" && grep -q 'Processing jobs from' "$log" && break
	kill -0 "$make" 2>/dev/null || { echo "make dev stopped; see $log"; exit 1; }
	sleep 1
done
grep -q 'Server running at' "$log" || { echo "The server didn't start; see $log"; exit 1; }
sleep 2

docker compose exec -T postgres psql -U postgres -q newsgeister \
	-c "set application_name = '$app'; begin; lock table item_images; select pg_sleep(600)" >/dev/null 2>&1 &
sleep 1
uuid=$(cat /proc/sys/kernel/random/uuid)
payload="{\"version\":1,\"id\":\"$uuid\",\"job\":\"items.image\",\"data\":{\"item_id\":0},\"dispatched_at\":$(date +%s)}"
job=$(psql -c "insert into jobs (queue, payload, available_at, created_at) values ('images', '$payload', now(), now()) returning id")
reserved=
for _ in $(seq 1 30); do
	[ "$(psql -c "select attempts from jobs where id = $job and reserved_at is not null")" = 1 ] && reserved=1 && break
	sleep 1
done
if [ -n "$reserved" ]; then
	echo "A worker runs job $job, which can't finish."
else
	echo "No worker took job $job within 30 s (busy with other jobs?); checking without a job in flight."
fi

echo "Sending Ctrl+C (SIGINT to the process group of make)."
start=${EPOCHREALTIME/./}
kill -INT -- "-$make"
while kill -0 "$make" 2>/dev/null && ((${EPOCHREALTIME/./} - start < max * 4000000)); do
	sleep 0.1
done
elapsed=$(((${EPOCHREALTIME/./} - start) / 100000))
sleep 1
failed=

echo "make dev returned after $((elapsed / 10)).$((elapsed % 10)) s (limit $max s)."
((elapsed <= max * 10)) || failed=1

left=$(session "$make")
if [ -n "$left" ]; then
	echo "Left behind:"
	echo "$left"
	failed=1
else
	echo "No process left behind."
fi

if listening "$port"; then
	echo "Something still listens on port $port."
	failed=1
fi

if [ -n "$reserved" ]; then
	state=$(psql -c "select attempts || ' attempt, reserved ' || (reserved_at is not null) from jobs where id = $job")
	lost=$(psql -c "select count(*) from failed_jobs where payload like '%$uuid%'")
	if [ -n "$state" ] && [ "$lost" = 0 ]; then
		echo "The cut-off job is still queued ($state): the queue runs it again once the reservation lapses."
	else
		echo "The cut-off job is gone from the queue (failed jobs: $lost)."
		failed=1
	fi
fi

if [ -n "$failed" ]; then
	echo "FAILED (see $log)"
	exit 1
fi
echo "OK"
