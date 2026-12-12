# Backups

The database is backed up every night to an S3-compatible bucket in another location, encrypted before it leaves the VM. Once a week the scheduler restores the newest backup into a database of its own, checks it and drops it. Both are recorded, show on `/admin` and alert the admins when they fail (`docs/how-to/monitoring.md`).

## What is backed up, and what isn't

- **The database, all of it:** `pg_dump --format=custom` of `DATABASE_URL`. People, sources, items with their texts and scores, subscriptions, votes, rules, the social graph, the digests' records, receipts, the queue and the cache. The dump streams through age (encryption) straight into the bucket; it never touches the VM's disk.
- **Not the files bucket** (raw article pages and data exports). We decided not to back it up:
  - raw HTML is kept 30 days and can be fetched again; the extracted text that matters is in the database;
  - a data export is made again in a minute;
  - the bucket is already off the VM, with its provider's durability.

  Backing it up would copy third-party pages into a second place for no use (ADR 0009 keeps them as short as possible).
- **Not the VM's own files:**
  - `deploy/.env` and the restore test's key: keep a copy in the password manager, see "Keys" below;
  - the Caddy volume: certificates are fetched again;
  - the logs: kept 14 days and not needed to recover.

## Schedule and rotation

| Task | When (UTC) | What |
| --- | --- | --- |
| `backup:run` | daily 02:47 | Dump, encrypt, upload as `postgres/YYYY/MM/DD/newsgeister-YYYYMMDDTHHMMSSZ.dump.age`, then delete what the rotation no longer keeps |
| `backup:restore-test` | Sundays 04:41 | Download the newest backup, decrypt it, `pg_restore` it into `<db>_restore_test_<time>`, check it, drop that database |

**The rotation** keeps 7 daily, 4 weekly and 6 monthly backups (`BACKUP_KEEP_DAILY`, `BACKUP_KEEP_WEEKLY`, `BACKUP_KEEP_MONTHLY`):

- a weekly backup is the newest of its ISO week, a monthly one the newest of its month;
- the oldest backup is at most about 7 months old (`domain.RetainBackups`, 217 days), which is what the privacy policy promises: a deleted account is gone from every backup after that;
- the app refuses a rotation that would keep backups longer (`config: … longer than the privacy policy says`).

**The restore test checks** that:

- every migration in the backup is one this release knows;
- users, sources, items, subscriptions and votes have rows;
- the newest item is less than 7 days older than the backup (a fetcher that had stopped).

It records the counts it found ("migrations 47 of 47, users 5,000, …"). The database user needs `CREATEDB`; the compose file's user has it.

**Alerts.** The `/admin` overview warns, and `monitor:check` emails the admins, when:

- the last backup failed;
- no good backup is newer than 26 hours;
- the last restore test failed;
- no restore test has passed in 8 days.

## Recovery point and time

- **Recovery point (RPO): 24 hours.** A backup is taken every night; losing the VM loses at most the day since the last one. The VM's disk is the only copy of the day's writes.
  - People's own data (votes, rules, friends, recommendations) is what a restore can't bring back; items are fetched again by the fetcher.
  - A shorter RPO would need WAL archiving (pgBackRest or WAL-G to the same bucket) or a managed PostgreSQL with point-in-time recovery. Not needed at launch.
- **Recovery time (RTO): about 2 hours,** most of it waiting for the new VM and DNS.
  - Measured with the load check's database (1.5 M items, 5,000 people, 19 GB on disk): the nightly backup took 27 minutes and is 8.6 GB, most of it the embeddings, which don't compress. Downloading it is a few minutes; `pg_restore --jobs=4` with the index builds is estimated at 30–60 minutes on 4 vCPUs (not measured: the machine lacked the disk for a second copy). The weekly restore test records its real duration in `backup_runs`; read it after the first Sunday.
  - Steps: a new VM with Docker (15–30 min), `deploy/` and `deploy/.env` from the password manager (10 min), the restore (below), DNS and Caddy's certificate (5–60 min, depending on the DNS TTL; keep it at 300 s).

## Keys

Backups are encrypted with [age](https://age-encryption.org) to every key in `BACKUP_AGE_RECIPIENTS` (comma-separated public keys). Use two:

1. **The operator's key.** Its secret half is kept **offline**: in the password manager and on paper in a safe place, never on the VM. It's the key a real restore uses.
2. **The restore test's key.** Its secret half is on the VM (`deploy/secrets/backup-restore-test.key`, mounted as a compose secret at `/run/secrets/backup-restore-test-key`, `BACKUP_AGE_IDENTITY_FILE`), so the weekly test can decrypt.

   Whoever takes the VM can read the backups with it, but they can read the live database anyway. What it adds is a check that the backups can really be read.

Make keys with `age-keygen` (age ≥ 1.3) or with the module's copy, `go tool age-keygen`, from a checkout. Both make post-quantum hybrid keys (`age1pq1…`) by default; the app accepts those and classic X25519 keys (`age1…`), but not a mix of the two in one list:

```shell
go tool age-keygen -o operator.key         # on your own machine; keep it offline
go tool age-keygen -y operator.key         # its public key, for BACKUP_AGE_RECIPIENTS
```

The restore test's key is made on the VM (`docs/how-to/deploy.md`). `app:doctor` checks that it matches one of the recipients.

**The bucket.** It gets credentials of its own (`BACKUP_ACCESS_KEY_ID`, `BACKUP_SECRET_ACCESS_KEY`) that can't touch the files bucket. If the provider supports it, give them write and read but not delete on the bucket and let a lifecycle rule expire objects after 220 days. Otherwise the app's rotation deletes them, which needs delete.

**Where the bucket lives.** Another provider or region than the VM, in the EU. Hetzner Object Storage in another location, Scaleway, OVHcloud or IONOS are examples; any S3-compatible service works (`BACKUP_ENDPOINT`, `BACKUP_REGION`, `BACKUP_USE_PATH_STYLE_ENDPOINT`).

## Restoring for real

On the new (or repaired) VM, with `deploy/` and `deploy/.env` in place and the image pulled:

```shell
cd deploy
docker compose up -d postgres
# The newest backup's name: the bucket's listing, or /admin's backup line.
aws s3 cp --endpoint-url "$BACKUP_ENDPOINT" "s3://$BACKUP_BUCKET/postgres/2027/01/01/newsgeister-20270101T024700Z.dump.age" backup.dump.age
go tool age -d -i operator.key backup.dump.age > backup.dump     # age ≥ 1.3 reads hybrid keys too
docker compose cp backup.dump postgres:/tmp/backup.dump
docker compose exec postgres pg_restore --no-owner --no-acl --exit-on-error \
  -U newsgeister -d newsgeister /tmp/backup.dump
docker compose up -d --wait        # migrate finds nothing to do, then everything starts
```

Then:

1. Delete `backup.dump`, `backup.dump.age` and the copy in the container.
2. Check `/admin`.
3. Take a backup at once: `docker compose exec web web backup:run`.

Decrypt on your own machine if you'd rather not bring the operator's key to the VM; then copy the plain dump over SSH.

**Restoring into a fresh database.** Restore into an empty database, not over a running one: `pg_restore` without `--clean` fails on existing tables. If the old database is still there, rename it first:

```shell
docker compose exec postgres psql -U newsgeister -d postgres -c 'alter database newsgeister rename to newsgeister_old'
docker compose exec postgres createdb -U newsgeister newsgeister
```

## Locally

`make start` runs MinIO with a `newsgeister-backups` bucket (`minio-setup` makes it). Two targets do a real round trip against the development database with a throwaway key (`storage/backup-keys/restore-test.key`, git-ignored, made on first use):

```shell
make backup         # pg_dump → age → MinIO
make restore-test   # MinIO → age → pg_restore into a database of its own → checks → drop
```

The host's `pg_dump` must be version 17 or newer, like the server. Otherwise `scripts/pg-tools.sh` runs the tools from the database's image (`BACKUP_PG_TOOLS`).

## Tests

- `internal/backup`: the rotation (daily, weekly, monthly; never the newest; never longer than `domain.RetainBackups`), and encryption round trips with throwaway X25519 and hybrid keys made at test time.
- `tests/feature/backups_test.go`: a backup and restore test of the test database for real (`pg_dump`, age, a local disk, `pg_restore`, the checks, the drop), the rotation of 60 older backups, a failing backup that warns, and no settings doing nothing.
