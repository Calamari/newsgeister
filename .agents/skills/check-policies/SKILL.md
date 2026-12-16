---
name: check-policies
description: Checks a change against the project's policies in docs/policies.md (logged-out pages, i18n and readability, action speed, component reuse and more). Use when asked to "check policies", and in every code review of this repository, alongside the correctness review.
---

# Check policies

`docs/policies.md` lists policies. Each `## Check when …` section says in which case it applies, then lists questions to check. This skill finds the sections that apply to a change and answers their questions.

## Steps

1. **Find the change.** Use what you were given (a PR number, a branch, a path). Otherwise review the current branch against `main`: `git diff origin/main...HEAD` plus uncommitted changes. For a PR, read its diff with `gh api repos/{owner}/{repo}/pulls/{n}/files` or check out its branch.
2. **Read `docs/policies.md` fresh** from the branch under review. Don't work from memory: the policies change.
3. **Pick the sections that apply.** Read each section's heading and first line and match it against the changed files and what the change does. When unsure, include the section. Name the sections you skipped in one line.
4. **Answer every question of each applying section** with evidence:
   - **Pass**: point at the code (`path:line`) or the test that shows it.
   - **Fail**: say what is missing or wrong, where, and the smallest fix.
   - **Doesn't apply**: only when the question clearly doesn't fit this change.
   - **Check by hand**: when it can only be seen in the running app (a link preview, layout on a phone) and you couldn't run it. If you can run the app (see the `run` skill and `docs/how-to/local-setup.md`), look instead.
   Read the code around the diff when needed: a duplicated component or an N+1 query is often only visible next to existing code.
5. **Report.** Lead with the failures, most serious first, then the items to check by hand, then one line with the count of passes. Group by section. Keep each line short and concrete. Don't list passes one by one unless asked.

## In a code review

Run this after (or alongside) the correctness review and put its findings in the same report under a "Policies" heading. A failed policy is a finding like a bug: it needs a fix or a stated reason before merging. Don't fix anything yourself unless the review was asked to fix.

## Adding policies

When a review finds a mistake that a question would have caught, suggest a new question for `docs/policies.md`, in the section it belongs to, or a new `## Check when …` section.
