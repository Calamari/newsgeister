// Package domain holds the core types shared by web, worker and fetcher:
// Source, Item, Signals, Label, Rule, User, Connection, Recommendation, Plan.
// Storage interfaces live with the package that uses them (ingest.Store, for
// example); package store implements them against Postgres.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package domain
