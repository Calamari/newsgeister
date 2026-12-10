#!/usr/bin/env bash
# Usage: scripts/run.sh NAME COMMAND...
# Runs COMMAND in the foreground and records its process group, so that
# `make stop` (from another terminal) can end it. Ctrl+C works as usual.
set -euo pipefail
cd "$(dirname "$0")/.."

name=$1
shift
dir=storage/framework/pids
mkdir -p "$dir"
ps -o pgid= $$ | tr -d ' ' >"$dir/$name.pid"
trap 'rm -f "$dir/$name.pid"' EXIT

"$@"
