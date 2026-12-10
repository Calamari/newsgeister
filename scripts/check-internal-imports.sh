#!/usr/bin/env bash
# Fails if any package under internal/ (including its tests) depends on
# Laravel Go (go.laravel.com), directly or transitively. See ADR 0001.
set -euo pipefail
cd "$(dirname "$0")/.."

# One line per package (test variants included): "<package>|<dep> <dep> ...".
violations=$(go list -test -f '{{.ImportPath}}|{{join .Deps " "}}' ./internal/... |
	awk -F'|' '{
		n = split($2, deps, " ")
		for (i = 1; i <= n; i++) if (deps[i] ~ /^go\.laravel\.com(\/|$)/) { print $1 " -> " deps[i]; break }
	}' |
	sort -u)

if [ -n "$violations" ]; then
	echo "internal/ must not import Laravel Go (ADR 0001):" >&2
	echo "$violations" >&2
	exit 1
fi

echo "ok: no package under internal/ depends on go.laravel.com"
