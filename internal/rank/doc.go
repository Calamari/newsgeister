// Package rank scores a user's candidate items at read time and builds the
// "Why?" reasons from the top features (architecture §7.2). It makes no model
// calls.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package rank
