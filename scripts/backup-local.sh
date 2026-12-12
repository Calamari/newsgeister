#!/usr/bin/env bash
# Usage: scripts/backup-local.sh backup|restore-test
# The nightly backup and the weekly restore test against the development
# database (make start), for real: pg_dump, age, the newsgeister-backups
# bucket in the local MinIO, pg_restore into a database of its own, the
# checks, and the drop. The key is a throwaway one, made on first use in
# storage/backup-keys/ (git-ignored); the PostgreSQL 17 client tools come
# from the database's image (scripts/pg-tools.sh) unless this machine has
# them. Production sets the same variables in deploy/.env
# (docs/how-to/backups.md).
set -euo pipefail
cd "$(dirname "$0")/.."

key=storage/backup-keys/restore-test.key
if [ ! -f "$key" ]; then
	mkdir -p "$(dirname "$key")"
	go tool age-keygen -o "$key" 2>/dev/null
	chmod 600 "$key"
fi

tools=""
if ! pg_dump --version 2>/dev/null | grep -Eq ' (1[7-9]|[2-9][0-9])\.'; then
	tools="$PWD/scripts/pg-tools.sh"
fi

export BACKUP_BUCKET="${BACKUP_BUCKET:-newsgeister-backups}"
export BACKUP_ENDPOINT="http://127.0.0.1:${FORWARD_MINIO_PORT:-9100}"
export BACKUP_USE_PATH_STYLE_ENDPOINT=true
export BACKUP_ACCESS_KEY_ID=newsgeister
export BACKUP_SECRET_ACCESS_KEY=newsgeister-secret
export BACKUP_AGE_RECIPIENTS="$(go tool age-keygen -y "$key")"
export BACKUP_AGE_IDENTITY_FILE="$PWD/$key"
export BACKUP_PG_TOOLS="$tools"

case "${1:-}" in
backup) exec go run . backup:run ;;
restore-test) exec go run . backup:restore-test ;;
*) echo "usage: $0 backup|restore-test" >&2; exit 2 ;;
esac
