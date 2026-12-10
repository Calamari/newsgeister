#!/usr/bin/env bash
# Stops the app processes started through scripts/run.sh (make dev, worker,
# fetcher, scheduler, scoring), then the docker compose services.
set -euo pipefail
cd "$(dirname "$0")/.."

own=$(ps -o pgid= $$ | tr -d ' ')
for file in storage/framework/pids/*.pid; do
	[ -e "$file" ] || continue
	pgid=$(cat "$file")
	if [ "$pgid" != "$own" ] && kill -0 -- "-$pgid" 2>/dev/null; then
		kill -TERM -- "-$pgid"
		echo "Stopped $(basename "$file" .pid)."
	fi
	rm -f "$file"
done

docker compose --profile laya stop
