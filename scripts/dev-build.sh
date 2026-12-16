#!/usr/bin/env bash
# Usage: scripts/dev-build.sh OUTPUT PACKAGE   (air's build command in make dev)
#
# Builds PACKAGE into OUTPUT, one build at a time. make dev runs two air
# watchers (web and queue) that rebuild on the same change; built side by
# side, both compile every changed package, which on a cold cache takes
# minutes. Built one after the other, the second finds the first's
# packages in the build cache and only compiles its own main and links.
# A lock left by a build that was killed (its pid is gone) is taken over.
set -euo pipefail
cd "$(dirname "$0")/.."

lock=storage/framework/dev-build.lock
mkdir -p storage/framework
until mkdir "$lock" 2>/dev/null; do
	owner=$(cat "$lock/pid" 2>/dev/null || true)
	if [ -n "$owner" ] && ! kill -0 "$owner" 2>/dev/null; then
		rm -rf "$lock"
		continue
	fi
	sleep 0.2
done
echo $$ >"$lock/pid"
trap 'rm -rf "$lock"' EXIT

go build -o "$1" "$2"
