// Package evals runs scorers over the eval set, an admin's hand-scored
// articles, and computes metrics: error per signal, type accuracy, label
// precision/recall, cost and latency (architecture §7.1).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package evals
