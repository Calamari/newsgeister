// Package decide defines the Decider interface, which answers questions
// about an article (signals, type, labels) with a confidence, and its Jev and
// LLM implementations (ADR 0003).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package decide
