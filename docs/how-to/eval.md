# Eval set: curate entries and compare scorers

The eval set is built from production articles: an admin picks scored articles, enters the values they think are right, and the runner measures each scorer against those entries. Architecture: `docs/architecture.md` §7.1.

## Curate entries

Open http://127.0.0.1:8000/admin/eval (signed in as an admin, see `docs/how-to/accounts.md`).

- Candidate lists: **Random** (the daily sample: the scheduler's `eval.sample` job picks `EVAL_DAILY_SAMPLE` scored items each day at 05:41; with `make scheduler` running), **Low confidence** (the active scorer routed them to review), **Disagreement** (items two scorers scored, largest difference first; stored scores stay listed after the shadow is switched off), **Search** (title or source).
- The article page shows the extracted text and the rubric form. **Blind mode** is on: the scorers' values are hidden until you save, so they don't steer your answers. Untick it to see them first.
- Saving creates an entry with a snapshot of the text, rubric version `v1`, the list it came from (`origin`) and a random split: 70 % `dev`, 30 % `test`. The page then shows the scorers' values next to yours.
- http://127.0.0.1:8000/admin/eval/entries lists entries with filters (split, origin, rubric version), 50 a page; edit or delete them there. Editing moves an entry to the current rubric version and keeps its snapshot and split.

Tune prompts and settings on `dev` only; compare scorers on `test`.

## Run an eval

```shell
make eval SCORER=laya-multilingual SPLIT=dev
# same as: go run ./cmd/eval --task signals --scorer laya-multilingual --split dev
```

`--split` is `dev`, `test` or `all`; `--scorer` defaults to the active one. The runner scores every entry of the split with the scorer, stores the run and each result, and prints the metrics:

- per score: mean absolute error (on 1–100) and the share within ±10
- `ai_disclosed` accuracy, type accuracy
- per label: precision, recall, F1
- cost (null when a call had no price) and p50/p95 latency per entry

Model calls of eval runs are logged in `ai_calls` under the task `eval_signals`, so they don't mix with production costs. The LLM scorers need `ANTHROPIC_API_KEY`; the runner stops with `provider disabled` without it, or once the day's model budget (`AI_DAILY_BUDGET_USD`, `docs/how-to/limits.md`) is spent, and stores no run.

http://127.0.0.1:8000/admin/eval/runs lists the runs; pick two to compare them side by side.
