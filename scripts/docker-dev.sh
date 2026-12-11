#!/usr/bin/env bash
# The app container's command (docker-compose.yml, `make start`): installs the
# npm packages when package-lock.json changed, creates .env with an app key on
# the first run, migrates, then runs the web server, the queue workers and Vite,
# each reloading on changes (`npm run dev`).
set -euo pipefail
cd "$(dirname "$0")/.."

lock=$(sha256sum package-lock.json)
if [ "$(cat node_modules/.installed 2>/dev/null)" != "$lock" ]; then
	npm ci --no-audit --no-fund
	echo "$lock" >node_modules/.installed
fi

if ! grep -q '^APP_KEY=..*' .env 2>/dev/null; then
	go run . key:generate
fi

go run . migrate --force

# A Vite that was killed leaves its address behind, and pages would load from it.
rm -f public/hot
exec npm run dev
