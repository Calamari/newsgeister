#!/usr/bin/env sh
# Usage: BACKUP_PG_TOOLS=/path/to/scripts/pg-tools.sh
# Runs pg_dump or pg_restore (the arguments) from the PostgreSQL 17 image,
# for a machine whose own client tools are older than the server (a
# development machine, a CI runner); the production image has its own.
# The connection comes from the PG* variables, which are passed by name,
# so the password never appears in a command line. stdin and stdout are
# the tool's, for the dump stream.
exec docker run --rm -i --network host \
	-e PGHOST -e PGPORT -e PGUSER -e PGPASSWORD -e PGDATABASE -e PGSSLMODE \
	"${PG_TOOLS_IMAGE:-pgvector/pgvector:pg17}" "$@"
