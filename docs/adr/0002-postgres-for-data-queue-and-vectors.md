# ADR 0002: PostgreSQL for data, job queue and vectors

Status: accepted · 2026-12-10

## Context
We need relational data (users, sources, social graph), a job queue, embeddings for similarity, and a crawl scheduler that several fetchers can share. Scale is unknown.

## Decision
- PostgreSQL with the `pgvector` extension for embeddings (Laravel Go has vector columns, indexes and similarity queries built in; raw SQL only where it falls short).
- Laravel Go's database queue driver: jobs live in Postgres, enqueued in the same transaction as the data change.
- Crawl scheduling by column, not cron: `sources.next_fetch_at`, claimed with `SELECT … FOR UPDATE SKIP LOCKED`.
- `events` table partitioned by month from the start.
- Redis only when a measured need appears.

## Consequences
+ One stateful system to run, back up and reason about.
+ Multiple fetchers/workers scale horizontally without coordination code.
− Queue throughput is bounded by Postgres; acceptable at our scale, switchable to Redis/SQS (both supported by Laravel Go).
