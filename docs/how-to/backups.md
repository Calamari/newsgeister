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
  - `deploy/.env`, `deploy/backup.env` and the restore test's key: keep a copy in the password manager, see "Keys" below;
  - the Caddy volume: certificates are fetched again;
  - the logs: kept 14 days and not needed to recover.

## Schedule and rotation

| Task | When (UTC) | What |
| --- | --- | --- |
| `backup:run` | daily 02:47 | Dump, encrypt, upload as `postgres/YYYY/MM/DD/newsgeister-YYYYMMDDTHHMMSSZ.dump.age`, then delete what the rotation no longer keeps |
| `backup:restore-test` | Sundays 04:41 | Check there is room, download the newest backup, decrypt it, `pg_restore` it into `<db>_restore_test_<time>`, check it, drop that database |

Both run in the scheduler container, the only one with the bucket's credentials and the restore test's key. Each gives up after `BACKUP_TIMEOUT` (default `2h`), and stops `pg_dump` or `pg_restore` with it; a failed upload stops `pg_dump` at once, so no dump is left holding its snapshot and locks.

**Size.** S3 takes at most 10,000 parts in one upload, and the app sends 8 MiB parts, so one object holds at most 80 GiB. A backup larger than 64 GiB goes on in further objects, `….dump.age.2`, `….dump.age.3`, …; the restore reads them in order and the rotation deletes them with their backup. There is no other size limit.

**The rotation** keeps 7 daily, 4 weekly and 6 monthly backups (`BACKUP_KEEP_DAILY`, `BACKUP_KEEP_WEEKLY`, `BACKUP_KEEP_MONTHLY`):

- a weekly backup is the newest of its ISO week, a monthly one the newest of its month;
- the oldest backup is at most about 7 months old (`domain.RetainBackups`, 217 days), which is what the privacy policy promises: a deleted account is gone from every backup after that;
- the rotation deletes anything older than that whatever the slots say, so a gap in the backups (expired credentials for a few months, say) can't keep an old one;
- the app refuses settings that would keep backups longer, counting all three: `BACKUP_KEEP_DAILY=365` or `BACKUP_KEEP_WEEKLY=52` are refused as well as `BACKUP_KEEP_MONTHLY=12` (`config: … longer than the privacy policy says`).

**Before it restores, the restore test:**

- drops restore test databases left from a run more than a day ago (a process that died mid-test leaves a whole copy of the database behind);
- checks the database's disk has free at least **3 times the newest backup's size** (the restored tables and indexes take two to three times the compressed dump). It reads that from `BACKUP_RESTORE_DATA_DIR`, the postgres volume mounted read-only into the scheduler. Too little room fails the test without restoring anything: `/admin` warns and the admins get an email, as for any failed restore test. Keep the VM's disk at least that free (`docs/how-to/deploy.md`, "What it needs").

**The restore test checks** that:

- the migrations table has rows, and every migration in the backup is one this release knows;
- users, sources and items have rows (an empty table fails the test);
- the newest item is less than `BACKUP_RESTORE_ITEMS_MAX_AGE` (default `168h`, 7 days) older than the backup: a fetcher that had stopped.

It records the counts it found ("migrations 47 of 47, users 5,000, …") and how long it took. The database user needs `CREATEDB`; the compose file's user has it.

**Alerts.** The `/admin` overview warns, and `monitor:check` emails the admins, when:

- the last backup failed;
- no good backup is newer than 26 hours;
- the last restore test failed;
- no restore test has passed in 8 days.

## Recovery point and time

- **Recovery point (RPO): 24 hours.** A backup is taken every night; losing the VM loses at most the day since the last one. The VM's disk is the only copy of the day's writes.
  - People's own data (votes, rules, friends, recommendations) is what a restore can't bring back; items are fetched again by the fetcher.
  - A shorter RPO would need WAL archiving (pgBackRest or WAL-G to the same bucket) or a managed PostgreSQL with point-in-time recovery. Not needed at launch.
- **Recovery time (RTO): about 1½ hours,** most of it waiting for the new VM and DNS.
  - Measured with the load check's database (1.5 M items, 5,000 people, 19 GB on disk): the nightly backup took 27 minutes and is 8.6 GB, most of it the embeddings, which don't compress.
  - The restore: the review restored a 0.9 GB backup of a smaller load database (150,000 items) in 32 seconds, index builds included. At that rate the 8.6 GB backup takes about 5 minutes; allow 15. `backup:restore` streams the backup into `pg_restore`, which therefore runs one job (`--jobs` needs a file). The weekly restore test records its real duration in `backup_runs`; read it after the first Sunday.
  - Steps: a new VM with Docker (15–30 min), `deploy/`, `deploy/.env` and `deploy/backup.env` from the password manager (10 min), the restore (below), DNS and Caddy's certificate (5–60 min, depending on the DNS TTL; keep it at 300 s).

## Keys

Backups are encrypted with [age](https://age-encryption.org) to every key in `BACKUP_AGE_RECIPIENTS` (comma-separated public keys). Use two:

1. **The operator's key.** Its secret half is kept **offline**: in the password manager and on paper in a safe place, never on the VM. It's the key a real restore uses.
2. **The restore test's key.** Its secret half is on the VM (`deploy/secrets/backup-restore-test.key`, mounted as a compose secret at `/run/secrets/backup-restore-test-key`, `BACKUP_AGE_IDENTITY_FILE`), so the weekly test can decrypt.

   Whoever takes the VM can read the backups with it, but they can read the live database anyway. What it adds is a check that the backups can really be read.

Make keys with the image, which carries `age-keygen` (from the age module the app is built with), or with the age CLI (`age-keygen`, age ≥ 1.3). Both make post-quantum hybrid keys (`age1pq1…`); the app accepts those and classic X25519 keys (`age1…`, `age-keygen -pq=false`), but not a mix of the two in one list:

```shell
# On your own machine, with Docker and the image; keep the file offline.
docker run --rm --entrypoint age-keygen newsgeister:latest > operator.key   # prints "Public key: age1pq1…"
grep 'public key' operator.key             # the same, for BACKUP_AGE_RECIPIENTS
# Or with age itself: age-keygen -o operator.key
```

The restore test's key is made on the VM the same way (`docs/how-to/deploy.md`). `app:doctor` checks that it matches one of the recipients.

**The bucket.** It gets credentials of its own (`BACKUP_ACCESS_KEY_ID`, `BACKUP_SECRET_ACCESS_KEY`, in `deploy/backup.env`) that only the scheduler container holds. Give them, on the backup bucket only:

- `s3:PutObject`, `s3:GetObject`, `s3:ListBucket` and `s3:DeleteObject` (the rotation deletes), plus `s3:AbortMultipartUpload`;
- nothing on any other bucket, and no bucket administration.

An AWS-style policy, for providers that take one:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    { "Effect": "Allow", "Action": ["s3:ListBucket"], "Resource": "arn:aws:s3:::newsgeister-backups" },
    { "Effect": "Allow", "Action": ["s3:PutObject", "s3:GetObject", "s3:DeleteObject", "s3:AbortMultipartUpload"],
      "Resource": "arn:aws:s3:::newsgeister-backups/*" }
  ]
}
```

Object lock (compliance mode, 8 days) is optional: it keeps someone who takes the VM from deleting the last week's backups, at the cost of the rotation failing to delete locked objects until the lock ends; the lock must stay shorter than 217 days.

**Where the bucket lives.** Another provider or region than the VM, in the EU. Hetzner Object Storage in another location, Scaleway, OVHcloud or IONOS are examples; any S3-compatible service works (`BACKUP_ENDPOINT`, `BACKUP_REGION`, `BACKUP_USE_PATH_STYLE_ENDPOINT`).

## Restoring for real

The image does it: `backup:restore` reads the backup from the bucket, decrypts it with the key file you give it and streams it into `pg_restore`. The VM needs nothing but Docker: no S3 client, no age, no Go.

On the new (or repaired) VM, with `deploy/`, `deploy/.env` and `deploy/backup.env` in place and the image pulled:

```shell
cd deploy
docker compose up -d postgres
# The operator's key, for this command only; delete it afterwards.
sudo install -m 600 -o 10001 /dev/stdin operator.key   # paste the key, then Ctrl-D (uid 10001 is the app's)
docker compose run --rm --no-deps -v "$PWD/operator.key:/run/operator.key:ro" scheduler \
  web backup:restore --key-file /run/operator.key
# --object postgres/2027/01/01/newsgeister-20270101T024700Z.dump.age restores another than the newest.
shred -u operator.key
docker compose up -d --wait        # migrate finds nothing to do, then everything starts
```

It refuses a database that already has tables, and prints the counts it found when it's done ("migrations 47 of 47, users 5,000, …").

Then:

1. Check `/admin`.
2. Take a backup at once: `docker compose exec scheduler web backup:run`.

**Restoring into a fresh database.** `backup:restore` goes into an empty database, never over a running one. If the old database is still there, rename it first:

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

- `internal/backup`: the rotation (daily, weekly, monthly; how long each setting keeps; nothing older than `Longest` after a gap; a backup's pieces), and encryption round trips with throwaway X25519 and hybrid keys made at test time.
- `tests/feature/backups_test.go`:
  - a backup and restore test of the test database for real (`pg_dump`, age, a local disk, `pg_restore`, the checks, the drop), the rotation of 60 older backups, old restore test databases dropped, an empty `items` table failing, and `backup:restore` into an empty database (and refusing a full one);
  - a failed upload stopping `pg_dump` within a second;
  - a restore test without room on the disk failing, warning and restoring nothing;
  - a failing backup that warns, and no settings doing nothing.
