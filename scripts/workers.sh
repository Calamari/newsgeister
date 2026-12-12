#!/usr/bin/env bash
# Usage: scripts/workers.sh WORKER_BINARY [queue:work options...]
# Runs the queue worker and, next to it, the agent worker (`worker agent`,
# which checks the agent queue every 250 ms), until either stops.
#
# Ctrl+C, `make stop` and air (`make dev`) signal the whole process group,
# so the workers get the signal themselves: they take no new job and finish
# the running ones. This script stays until they are gone, so that whoever
# started it (air, make) sees when they really stopped. A job still running
# after WORKER_STOP_GRACE seconds (default 10; air in `make dev` cuts it at
# its kill_delay) is killed with its worker; the queue hands it out again
# once its reservation lapses (a minute).
set -uo pipefail

bin=$1
shift
"$bin" "$@" &
"$bin" agent &
workers=$(jobs -p)

running() {
	for pid in $workers; do
		kill -0 "$pid" 2>/dev/null && return 0
	done
	return 1
}

stop() {
	trap '' INT TERM
	local tenths=$((${WORKER_STOP_GRACE:-10} * 10))
	while running && ((tenths-- > 0)); do
		sleep 0.1
	done
	kill -KILL $workers 2>/dev/null
	wait
	exit 130
}
trap stop INT TERM

wait -n
kill 0 2>/dev/null
wait
