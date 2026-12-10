// Package domain holds the core types shared by web, worker and fetcher:
// Source, Item, Signals, Label, Rule, User, Connection, Recommendation, Plan.
// It defines the repository interfaces that package store implements.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package domain
