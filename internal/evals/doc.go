// Package evals stores the eval set, computes metrics (error per signal,
// label precision/recall, cost, latency) and records runs (architecture §7.1).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package evals
