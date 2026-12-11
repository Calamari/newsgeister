#!/usr/bin/env bash
# Usage: scripts/workers.sh WORKER_BINARY [queue:work options...]
# Runs the queue worker and, next to it, the agent worker (`worker agent`,
# which checks the agent queue every 250 ms), until either stops.
set -uo pipefail

bin=$1
shift
"$bin" "$@" &
"$bin" agent &
wait -n
kill 0 2>/dev/null
