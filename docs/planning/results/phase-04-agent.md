# Phase 4 – Agent, rules and stats: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-04-agent.md`. How it works: `docs/how-to/agent.md`.

## What was built

- **Rule DSL** (`internal/rules`, framework-free): parse (strict JSON), validate with readable sentences ("Turning down needs a factor from 0.05 to 0.95, not 5."), evaluate with three-valued logic (a missing or untrusted value never matches, `not` of it neither), explanations generated in code ("Hide stories with AI above 80 and facts below 40, from any source. AI counts only where a language model gave it with enough confidence."). Limits: 4 levels, 12 conditions, 50 rules per person, factors 0.05–0.95 / 1.05–3, total 0.05–3.
- **Rules in the stream** (`internal/rank`, `stream/`): rules run before the score; always show beats hide, the Settings filters and "only strong matches"; hide beats ranking; factors multiply (score + ln factor). "Why?" names the rule ("Your rule “Turn down funding announcements” ranked this lower."). Turning a rule on or off, renaming, deleting or applying one moves the person's ranking generation, so the next stream request ranks anew.
- **Simulation** (`rank.Simulate`, `stream.Simulate`): ranks the person's stories of the last 7 days with `rank.Rank` itself, without and with the rule, next to their other rules. The same code counts what each rule did for Your rules.
- **Labels**: global and growable. The labels task has its own labeller (`LABELS_SCORER`, auto: an LLM with a key, none without), one call per article for all active labels, in enrichment before the item is ready. The rubric keeps the fifteen labels it was built with (`labels.rubric`), so `rubric_version` stays. A rule's new label is created on Apply (definition from the agent), limited per person and day and in all, and backfilled over the ready stories of the last 7 days, newest first, on the `labels` queue with visible progress. Only labels of an `llm-*` labeller are shown on tiles, matched by topics and by rules; Laya's are stored in `item_labels` only. `/admin/labels`: counts of people (never who), rules and stories, turn off/on, merge.
- **Agent** (`/agent`, `?item=` from the tile's new agent button on the stream and Saved):
  - left: the story with signals and "Why was it shown?" (worked out by ranking it now, with the person's rules; never friends), then Your rules;
  - right: the conversation (`ChatBubble`), proposals (`ProposalOption` with Apply), quick answers and the `Composer`.
  - Quick answers work without a language model and are labelled so: Too much hype, Looks machine-written, Not my topic, The score seems wrong (a reader flag for the eval, with an optional note), Bad source (only strong matches, turn down, unsubscribe with confirmation).
  - With `ANTHROPIC_API_KEY`: an LLM tool loop through the official Go SDK (`internal/ai/agent`, task `agent`): `get_story`, `list_labels`, `list_my_rules`, `list_my_sources`, `simulate_rule`, `propose_rules`. Proposals are checked and simulated in code; invalid ones go back to the model once, then are dropped; at most 3. Article text only inside `<untrusted_article>`. Replies come from a queued job on the `agent` queue; the page polls.
  - Conversations, messages, rules and stats are private (owner checked on every id); conversations are deleted 30 days after their last message. Limits: 40 written messages per person and day (`AGENT_DAILY_MESSAGES`), 10 messages a minute, 6 model calls and 60,000 tokens per turn; costs in `ai_calls` under `agent`.
- **Your rules** (`/rules`, linked from Settings and the Agent): Checkbox rows with name, "Made 2 December · hid 11 stories since", the explanation, rename and delete (with confirmation). Counts are deferred and cached for an hour per ranking generation.
- **Stats** (`/stats`): 7 days / 30 days / All time with the real dates; StatTiles, FunnelChart, DailyBars (days) or our PeriodBars (weeks, months), SignalCompare over scored stories only (trusted AI only), "What your votes taught the filter" (trusted labels of liked and disliked stories, rules made, "Review with the agent"), and a DataTable by source with a total row. Rollups in `stats_daily` by an hourly job (incremental, idempotent); today and any day not rolled up are computed live with the same query.
- **Phase 3 follow-ups**: chips and topic matching only from the LLM labeller (the "sure" Laya labels no longer show); "Tell the agent" on tiles; Stats and Agent replace "Coming soon".

Migration `2026_12_17_000000_create_agent_tables` (architecture §9 updated). New env: `LABELS_SCORER`, `LABELS_PER_DAY`, `LABELS_MAX_ACTIVE`, `AGENT_DAILY_MESSAGES`, `AGENT_MODEL` (`.env.example`). New queues `agent` and `labels` (`make worker` takes them; `docs/how-to/local-setup.md`). Scheduled: `stats.rollup` hourly, `agent.prune` daily 03:47.

### Components

From the design system: `ChatBubble`, `ProposalOption`, `Composer`, `Checkbox` (rule rows), `StatTile`, `FunnelChart`, `DailyBars`, `SignalCompare`, `DataTable`, `SegmentedControl`, `Card`, `Button`, `IconButton` (`agent`, `trash`), `Logo`, `SelectField`, `TextField`. Our own, on `/dev/components`, CSS with tokens only in `resources/css/components.css`:

- **RuleList**: Your rules (Checkbox rows with rename and delete), used on the Agent page and `/rules`.
- **PeriodBars**: `DailyBars` drawn with its own classes for weeks and months; `DailyBars` always says "in N days".
- **StreamTile** gained the agent button and a `whyLabel` ("Why was it shown?" on the Agent page).

## Decisions taken without the product owner

1. **The rubric keeps its fifteen labels; new labels have their own task.** A label added later never changes `rubric_version`. With a key the fifteen are asked twice (rubric and labeller); the rubric's answers are no longer shown.
2. **The labeller defaults to the smaller model** (`llm-haiku`): a yes/no question per label is easier than the rubric, and every article gets the call. `LABELS_SCORER` picks another.
3. **Trusted = a labeller named `llm-*`**, as for AI values in phase 3. Topic matching of subscriptions now uses these labels too (phase 3 limitation D6).
4. **The agent's model is the current Opus at medium effort** (config value; `AGENT_MODEL`). A refusal becomes a notice ("The agent can't help with that"); server-side refusal fallbacks are not used, like the other tasks.
5. **The model may propose rules and "Just this one" only**; changing a subscription (only strong matches, unsubscribe) is offered by the Bad source quick answer, where the app writes it.
6. **Simulation numbers count stories, one per cluster, over the last 7 days**: hidden = shown without the rule, not with it (stories the filters drop anyway don't count). The stream's own window is 3 days, so applying loses only the hidden stories within it (equal in the smoke run).
7. **A rule's factor adds ln(factor) to the score**, so it multiplies the story's weight; always show also beats "only strong matches".
8. **Your rules' counts start when the rule was made** (at most 30 days): right after Apply they read 0 until new stories arrive.
9. **Stats count by arrival**: every number is about the stories that arrived in the period, so the funnel never exceeds 100 %. A story arrives when published or when the person subscribed, if later. UTC days. Saved: saved in the period and still saved (all time: saved now).
10. **"What your votes taught the filter"** shows the trusted labels of the stories liked and disliked (latest 500 votes in the period), not the taste vector, which has no names.
11. **The score seems wrong** writes `eval_flags`; admins see the item and notes under "Flagged by readers" on /admin/eval, never who; saving an entry clears the flags. The next message in that conversation becomes the note.
12. **The daily cap counts written messages to the language model only**; quick answers are limited to 10 a minute.
13. **Quick-answer thresholds** are the round value just below the story's (hype 78 → "above 70"); AI at most 70.
14. **Merging**: the rubric's labels can't be merged away; turning a label off keeps it on the stories labelled before.
15. **JIT is off** for the queries on the raw connection (stream, stats): on the stats query it cost 130 ms of compile time.

## Smoke run results

On the dev database (phase 3 data: 929 ready stories, 27 subscriptions of `smoke_reader`), no Anthropic key, web server only (quick answers need no worker). Playwright, deviceScaleFactor 2.

1. Signed in as `smoke_reader`, opened three stories from the stream (`/items/{id}/open`), so Read is not zero.
2. Stream total before: **869**.
3. `/agent?item=1835` (Golem.de, hype 70; the tile's agent button links there) → "Too much hype". Proposals: "Hide hype above 60 from Golem.de — Would have hidden **9** of the 917 stories from the last 7 days", "Turn down hype above 60 — Would have turned down 50 …", "Just this one".
4. Applied the first: stream total after **860**, so the stream lost exactly **9**. The story's "Why was it shown?" now says "Your rule “Hide hype above 60 from Golem.de” hides it now."
5. Your rules shows the rule ("Made 11 December · hid 0 stories since": no story arrived since, the fetcher wasn't running).
6. Stats (30 days, 12 November – 11 December 2026): Arrived 919 from 25 sources, Shown 17 (2 %), Read 3, Liked 1, Saved 1; one rule made. Most arrivals fall in the week the sources were subscribed (the backlog of the subscription day).

| Screen | 1440 px | 390 px |
| --- | --- | --- |
| Agent, with the story | [agent-story-1440](phase-04/agent-story-1440.png) | |
| Agent, with proposals | [agent-proposals-1440](phase-04/agent-proposals-1440.png) | [agent-proposals-390](phase-04/agent-proposals-390.png) (after Apply) |
| Agent, applied | [agent-applied-1440](phase-04/agent-applied-1440.png) | |
| Your rules | [rules-1440](phase-04/rules-1440.png) | [rules-390](phase-04/rules-390.png) |
| Stats, 7 days | [stats-1440](phase-04/stats-1440.png) | [stats-390](phase-04/stats-390.png) |
| Stats, 30 days | [stats-30d-1440](phase-04/stats-30d-1440.png) | |
| Stream with the agent button | [stream-1440](phase-04/stream-1440.png) | |

## Benchmarks

This sandbox: 4 cores, Postgres 17 + pgvector in Docker, each benchmark on a database of its own, dropped afterwards. The phase 3 code measured on the same machine and database as a reference.

**Stream with 20 enabled rules, 50,000 items in the window** (`TestRulesBenchmark`, on the phase 3 seed of `TestStreamBenchmark`). The 20 rules use every kind: signals, labels, topics on any source, type, language, source scopes, groups and `not`, with every action (one always-show rule scoped to one source). Labels and topics on any source mean every candidate comes with its title, summary, labels, type and language.

| | p50 | p95 |
| --- | --- | --- |
| Phase 3 code, no rules (same machine) | 94–98 ms | 117–125 ms |
| This branch, no rules | 103–105 ms | 128–129 ms |
| Candidates query, 20 rules | 93–95 ms | 117–119 ms |
| Scoring in Go, 20 rules | 21 ms | 46–48 ms |
| **Rank, all of it, 20 rules (in process)** | **129–139 ms** | **157–165 ms** |
| **`GET /stream` through HTTP, cache miss, 20 rules** (phase 3 client, 100 runs) | **139–147 ms** | **165–178 ms** |
| Simulate a rule over 7 days, 30 subscriptions | 150–163 ms | 194–213 ms |
| `POST /agent/messages` quick answer (two simulations, HTTP, 8 runs) | 488 ms | 821 ms |

**The 150 ms target for the stream with 20 rules is missed by 15–30 ms at p95** with this rule set; p50 is under it. The simulation is within its 300 ms. What got it from 344/390 ms to here: rule-only candidate fields behind one pointer allocated in chunks, label lists split once, unasked rule labels tested per label in SQL (the `except` subquery ran in the Gather leader for 50,000 rows), summaries joined into the candidates query, only always-show rules' own sources skip the prefilters, and rules plus features worked out in parallel goroutines. Options to close the rest are under "What the product owner should look at".

**Label backfill**: fake keyword labeller, 2,000 stories: 584–677 stories/s (database writes dominate). **Laya as labeller** (one real measurement, 15 labels per call, 20 real articles of the dev database, while other benchmarks ran): p50 7.4 s, p95 34.9 s per article. Laya is far too slow for the labels task on this CPU; its labels are stored only anyway.

**Stats** (`TestStatsBenchmark`, seeded in 54 s): 50 sources with 30 stories a day for a year (547,500 ready items, scored), a heavy reader following all 50 for a year with **2,025,750 events** and 4,000 votes, and 1,000 more people following 30 sources each for 40 days. The first rollup (a year, everyone) took 5 min and wrote 1,138,425 rows.

| | p50 | p95 |
| --- | --- | --- |
| **`GET /stats?period=7d`** (heavy reader, HTTP, Inertia, 60 runs) | **56 ms** | **77 ms** |
| **`GET /stats?period=30d`** | **58 ms** | **71 ms** |
| **`GET /stats?period=all`** (a year of rollups) | **127 ms** | **150 ms** |
| Live query of today, heavy reader (in process) | 81 ms | 97 ms |
| Rolled-up rows: 7 / 30 / 400 days | 1.5 / 4.8 / 67 ms | 6 / 6 / 80 ms |
| Rollup of one day for 1,001 people (28,045 rows, the job's unit of work) | 5.8 s | 6.0 s |

All within the 200 ms target. The live query fell from 143/244 ms to 81/97 ms by an index-friendly lower bound on arrivals, votes looked up by item, and JIT off (decision 15).

## What the product owner should look at

1. **Stream p95 with 20 rules** (above): accept 165–178 ms for a person with 20 content-heavy rules, or choose a fix: cap rules that read labels or topics on any source, keep each person's candidates for a few minutes across visits, or precompute per-source content (normalized text, trusted labels) at ingest.
2. **The labeller model and the double asking** of the fifteen rubric labels with a key (decisions 1–2).
3. **The agent's model and effort** (decision 4), and whether the model may also propose subscription changes (decision 5).
4. **Stats by arrival** (decision 9): the numbers are consistent, but a new account sees most arrivals on its subscription day.
5. The quick-answer wording and thresholds (decision 13), and whether Not my topic should also offer topic rules from words when a story has no labels.
6. Only the fake API has talked to the agent: please try it once with a key (`ANTHROPIC_API_KEY`, `make worker` for the `agent` queue).

## How to test it

```sh
make start && make laya        # Postgres, MinIO, Mailpit; Laya scores without a key
go run . migrate
make dev                       # web, worker (all queues incl. agent and labels), Vite
make fetcher                   # new stories, so rule counts and Stats move
go test ./tests/feature -run 'Agent|Quick|Rules|Label|Stats|Score|Conversation'
```

Test account: register at http://127.0.0.1:8000/register, open the verification link from the worker's log, sign in, subscribe to sources at http://127.0.0.1:8000/sources. For admin pages: `go run . users:make-admin <handle>`.

- http://127.0.0.1:8000/stream: the fourth button on a tile ("Tell the agent what is wrong with it") opens the Agent with that story; also on Saved.
- http://127.0.0.1:8000/agent?item={id}: each quick answer; Apply a rule, reload the stream (the story count drops by the simulated number; "Why?" names the rule); "Just this one" dislikes; Bad source → Unsubscribe asks first; The score seems wrong → write a note as the next message.
- Written messages: without a key a notice; with a key the agent answers (the page polls), and `ai_calls` lists the calls under `agent`.
- http://127.0.0.1:8000/rules (also from Settings and the Agent): untick, rename, delete.
- http://127.0.0.1:8000/stats: 7 days / 30 days / All time. `make scheduler` runs the hourly rollup; until it has, Stats computes the days live.
- Admin: http://127.0.0.1:8000/admin/labels (turn off, merge), http://127.0.0.1:8000/admin/eval?list=user_flag.
- http://127.0.0.1:8000/dev/components: RuleList, PeriodBars, StreamTile without the agent button.
- Benchmarks: `STREAM_BENCH_DATABASE_URL=…/newsgeister_bench go test ./tests/feature -run 'TestStreamBenchmark|TestRulesBenchmark' -v`, `STATS_BENCH_DATABASE_URL=…/newsgeister_stats go test ./tests/feature -run TestStatsBenchmark -v -timeout 60m`, `LAYA_LABELS_DATABASE_URL=… go test ./tests/feature -run TestLayaLabellerBenchmark -v` (empty databases of their own; drop them afterwards).

## Known limitations and follow-ups

- **No real model run**: the agent and the LLM labeller ran only against a fake Messages API (through the real SDK) and the keyword fake. Prompt quality is untested.
- **Stream p95 with 20 content-heavy rules** is above 150 ms (Benchmarks).
- **Laya is too slow as a labeller** (seconds per article); without a key there are no labels for tiles or rules.
- **Your rules counts start at creation**, so a new rule reads "hid 0 stories since" until stories arrive.
- **Stats after unsubscribing**: rolled-up days keep the source; days recounted later (the last 8 for active readers) drop it. A story that joins a cluster after its day was rolled up keeps its old count until the day is recounted.
- **Prompt caching** is not used for the agent's fixed system prompt and tools yet.
- **The daily message cap uses UTC days.**
- **The agent's conversation list**: the page shows the latest conversation via its URL only; there is no list of earlier conversations (they expire after 30 days anyway).

## Review findings and fixes

(To be filled in after the review.)
