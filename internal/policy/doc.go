// Package policy decides who may see what of whom: the visibility table in
// architecture §8.2. Every cross-user read goes through it; Laravel Go
// policies in the web app call it.
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package policy
