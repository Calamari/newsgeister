# ADR 0007: Laya as the self-hosted decision model

Status: accepted · 2026-12-10

## Context
Signals, article types and labels are typed decisions (choice, score, yes/no probability) made once per article. The first candidate, Jev, is a hosted API in early access with unclear terms and data handling. Laya (github.com/NandhaKishorM/laya, Apache 2.0, v0.6.0 beta) is an open decision engine that answers typed questions in one forward pass, returns calibrated probabilities, prediction sets and an `auto`/`review` route, runs on CPU, and ships a Dockerfile and an HTTP server (`laya-serve`, `POST /v1/systemone`, `GET /health`).

## Decision
- Laya replaces Jev as the decision model behind the `Decider` interface.
- It runs as its own container: in `docker-compose.yml` for local development and tests, built from the upstream Dockerfile (CPU by default), weights baked in or cached in a volume.
- The Go side talks to it over HTTP; nothing in `internal/` depends on Python.
- Engine choice (classic multilingual encoder vs. the LLM-reader engine) is made by the eval set; German quality must be shown first.
- Laya's `route = review` and prediction sets feed the eval candidate list (uncertain articles).

## Consequences
+ No per-call cost and no article text leaves our infrastructure for decisions.
+ Local tests can run against a real model.
− We run and size a model server ourselves (CPU; GPU optional later).
− Beta software: pin the version and the weights revision.
− The LLM-reader engine's base model has its own license, to be checked if that engine is chosen.
