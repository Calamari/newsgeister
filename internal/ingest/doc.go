// Package ingest discovers, fetches, extracts and deduplicates articles:
// feed autodiscovery, RSS/Atom and page watching, main-content extraction,
// simhash dedup (architecture §5).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package ingest
