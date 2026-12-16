# Build process

How phases 1–8 of [`plan.md`](plan.md) are built.

For every phase:

1. **Plan**: the coordinator writes a phase spec in `docs/planning/phases/phase-NN-<name>.md` (scope, decisions, done criteria).
2. **Build**: a builder agent implements the spec on the working branch, with tests and docs, in Conventional Commits.
3. **Review**: an independent agent reviews the code (correctness, security, architecture rules), checks it against [`docs/policies.md`](../policies.md) with the `check-policies` skill, and runs benchmarks. It doesn't see the builder's reasoning, only the code and the spec.
4. **Fix**: findings that matter are fixed and re-verified.
5. **Merge**: a pull request into `main` with a Conventional Commit title and a description of only that phase; squash-merged once CI is green.
6. **Result**: `docs/planning/results/phase-NN-<name>.md` records what was built, decisions taken without the product owner, what to look at, and how to test it.

Decisions that need the product owner are collected in the result file. Work only stops for serious or unclear decisions.
