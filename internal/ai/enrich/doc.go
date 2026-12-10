// Package enrich takes an extracted item to ready: language, signals from the
// active scorer (and a shadow scorer for a share of items), embedding and
// story clustering. Summaries are a separate step, so an item doesn't wait
// for them (architecture §5).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package enrich
