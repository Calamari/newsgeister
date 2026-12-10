// Package decide defines the Decider interface, which answers typed questions
// about an article (scores, choices, yes/no) with a confidence, and its Laya
// and LLM implementations (ADR 0003, ADR 0007).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package decide
