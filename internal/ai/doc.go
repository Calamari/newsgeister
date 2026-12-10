// Package ai is the gateway for every model call: a model registry from
// config, prompt and rubric versions, retries, and cost logging to ai_calls
// (architecture §7).
//
// Like everything under internal/, it must not import Laravel Go (ADR 0001).
package ai
