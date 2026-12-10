// Package store holds the Postgres repositories: adapters for the
// interfaces that package domain defines, including the mapping between
// database rows and domain types.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package store
