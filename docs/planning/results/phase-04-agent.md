# Phase 4 – Agent, rules and stats: result

Branch `claude/dazzling-dijkstra-j0pfjs`. Spec: `docs/planning/phases/phase-04-agent.md`. How it works: `docs/how-to/agent.md`.

## What was built

- **Rule DSL** (`internal/rules`, framework-free): parse (strict JSON), validate with readable sentences ("Turning down needs a factor from 0.05 to 0.95, not 5."), evaluate with three-valued logic (a missing or untrusted value never matches, `not` of it neither), explanations generated in code ("Hide stories with AI above 80 and facts below 40, from any source. AI counts only where a language model gave it with enough confidence."). Limits: 4 levels, 12 conditions, 50 rules per person, factors 0.05–0.95 / 1.05–3, total 0.05–3.
- **Rules in the stream** (`internal/rank`, `stream/`): rules run before the score; always show beats hide, the Settings filters and "only strong matches"; hide beats ranking; factors multiply (score + ln factor). "Why?" names the rule ("Your rule “Turn down funding announcements” ranked this lower."). Turning a rule on or off, renaming, deleting or applying one moves the person's ranking generation, so the next stream request ranks anew.
- **Simulation** (`rank.Base`, `stream.Simulator`): ranks the person's stories of the last 7 days as the stream does, without and with the rule, next to their other rules; only the candidates the rule matches are scored again and only their clusters ranked again. The agent reads the stories ahead (when the Agent opens for a story, and while the model thinks) and shares them for 2 minutes. Your rules counts each rule on its own (`rank.Reach`, below).
- **Labels**: global and growable. The rubric keeps the fifteen labels it was built with (`labels.rubric`), so `rubric_version` stays; the LLM scorer's answers to them are its labels. The labels task has its own labeller (`LABELS_SCORER`, auto: an LLM with a key, none without) that asks only the other active labels, one call per story, in a job of its own on the `labels` queue after the story is ready (never holding it up or failing it). A rule's new label is created on Apply (definition from the agent), limited per person and day and in all, and backfilled over the ready stories of the last 7 days, newest first, on the `labels` queue; the person sees the progress on the proposal and in Your rules. Only labels of an `llm-*` labeller are shown on tiles, matched by topics and by rules; Laya's are stored in `item_labels` only. `/admin/labels`: counts of people (never who), rules and stories, turn off/on (on starts a backfill), merge (durable).
- **Agent** (`/agent`, `?item=` from the tile's new agent button on the stream and Saved):
  - left: the story with signals and "Why was it shown?" (worked out by ranking it now, with the person's rules; never friends), then Your rules;
  - right: the conversation (`ChatBubble`), proposals (`ProposalOption` with Apply), quick answers and the `Composer`.
  - Quick answers work without a language model and are labelled so: Too much hype, Looks machine-written, Not my topic, The score seems wrong (a reader flag for the eval, with an optional note), Bad source (only strong matches, turn down, unsubscribe with confirmation).
  - With an Anthropic key (`NEWSGEISTER_ANTHROPIC_API_KEY`, then `ANTHROPIC_API_KEY`): an LLM tool loop through the official Go SDK (`internal/ai/agent`, task `agent`, medium effort, prompt caching, server-side refusal fallbacks): `get_story`, `list_labels`, `list_my_rules`, `list_my_sources`, `simulate_rule`, `propose_rules`. Proposals are checked and simulated in code; invalid ones go back to the model once, then are dropped; at most 3. Article text only inside a delimiter with a random code per turn. Replies come from a queued job on the `agent` queue, worked by an agent worker that checks every 0.25 s; the page polls.
  - Conversations, messages, rules and stats are private (owner checked on every id); conversations are deleted 30 days after their last message. Limits: 20 messages to the model per person and day (`AGENT_DAILY_MESSAGES`; quick answers don't count), 10 messages a minute, 6 model calls and 60,000 tokens per turn; costs and cache tokens in `ai_calls` under `agent`.
- **Your rules** (`/rules`, linked from Settings and the Agent): Checkbox rows with name, "Made 2 December · would hide 11 stories since", what its labels wait for, the explanation, rename and delete (with confirmation). Each count is what the rule would do on its own over the stories since it was made, at most 7 days back; deferred, counted in one pass for all rules not cached, and cached for an hour per rule.
- **Stats** (`/stats`): 7 days / 30 days / All time with the real dates; StatTiles, FunnelChart, DailyBars (days) or our PeriodBars (weeks, months), SignalCompare over scored stories only (trusted AI only), "What your votes taught the filter" (trusted labels of liked and disliked stories, rules made, "Review with the agent"), and a DataTable by source with a total row. Arrived follows the stream. Rollups in `stats_daily` by an hourly job (incremental, idempotent, in pieces; days older than 8 days are frozen); today and any day not rolled up are computed live with the same query.
- **Phase 3 follow-ups**: chips and topic matching only from the LLM labeller (the "sure" Laya labels no longer show); "Tell the agent" on tiles; Stats and Agent replace "Coming soon".

Migrations `2026_12_17_000000_create_agent_tables` and `2026_12_18_000001_add_stream_match_columns` (architecture §9 updated). New env: `LABELS_SCORER`, `LABELS_PER_DAY`, `LABELS_MAX_ACTIVE`, `AGENT_DAILY_MESSAGES`, `AGENT_MODEL`, `NEWSGEISTER_ANTHROPIC_API_KEY`, `STREAM_SIMULATION_TTL` (`.env.example`). New queues `agent` and `labels` (`make worker` takes them and runs the agent worker; `docs/how-to/local-setup.md`). Scheduled: `stats.rollup` hourly, `agent.prune` daily 03:47.

### Components

From the design system: `ChatBubble`, `ProposalOption`, `Composer`, `Checkbox` (rule rows), `StatTile`, `FunnelChart`, `DailyBars`, `SignalCompare`, `DataTable`, `SegmentedControl`, `Card`, `Button`, `IconButton` (`agent`, `trash`), `Logo`, `SelectField`, `TextField`. Our own, on `/dev/components`, CSS with tokens only in `resources/css/components.css`:

- **RuleList**: Your rules (Checkbox rows with rename and delete), used on the Agent page and `/rules`.
- **PeriodBars**: `DailyBars` drawn with its own classes for weeks and months; `DailyBars` always says "in N days".
- **StreamTile** gained the agent button and a `whyLabel` ("Why was it shown?" on the Agent page).

## Decisions taken without the product owner

1. **The rubric keeps its fifteen labels; new labels have their own task.** A label added later never changes `rubric_version`. Superseded by D2: the fifteen are asked once, by the LLM scorer, and the labeller asks only the rest.
2. **The labeller defaults to the smaller model** (`llm-haiku`): a yes/no question per label is easier than the rubric, and every article gets the call. `LABELS_SCORER` picks another.
3. **Trusted = a labeller named `llm-*`**, as for AI values in phase 3. Topic matching of subscriptions now uses these labels too (phase 3 limitation D6).
4. **The agent's model.** Superseded by D3: the default in `internal/ai/defaults.json` at medium effort, with server-side refusal fallbacks; a refusal the fallback declines too becomes a notice ("The agent can't help with that").
5. **The model may propose rules and "Just this one" only**; changing a subscription (only strong matches, unsubscribe) is offered by the Bad source quick answer, where the app writes it.
6. **Simulation numbers count stories, one per cluster, over the last 7 days**: hidden = shown without the rule, not with it (stories the filters drop anyway don't count). The stream's own window is 3 days, so applying loses only the hidden stories within it (equal in the smoke run).
7. **A rule's factor adds ln(factor) to the score**, so it multiplies the story's weight; always show also beats "only strong matches".
8. **Your rules' counts start when the rule was made** (at most 7 days back), and count what the rule would do on its own (F8): right after Apply they read 0 until new stories arrive.
9. **Stats count by arrival**: every number is about the stories that arrived in the period, so the funnel never exceeds 100 %. Arrival follows the stream (D6). UTC days. Saved: saved in the period and still saved (all time: saved now).
10. **"What your votes taught the filter"** shows the trusted labels of the stories liked and disliked (latest 500 votes in the period), not the taste vector, which has no names.
11. **The score seems wrong** writes `eval_flags`; admins see the item and notes under "Flagged by readers" on /admin/eval, never who; saving an entry clears the flags. The next message in that conversation becomes the note.
12. **The daily cap counts written messages to the language model only**; quick answers are limited to 10 a minute. (The first round claimed this while quick answers were stored as the person's messages and did count; fixed in F1.)
13. **Quick-answer thresholds** are the round value just below the story's (hype 78 → "above 70"); AI at most 70.
14. **Merging**: the rubric's labels can't be merged away; a merged label can't be merged again. Turning a label off keeps it on the stories labelled before, but rules naming it match nothing until it is on again.
15. **JIT is off** for the queries on the raw connection (stream, stats): on the stats query it cost 130 ms of compile time.

## Smoke run results

From the first round, before the fixes; the wording on proposals and Your rules has changed since ("… of the M stories your stream showed in the last 7 days", "would hide N stories since").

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

Re-measured after the review fixes. This sandbox: 4 cores, Postgres 17 + pgvector in Docker (`shared_buffers` 128 MB), Go's default `GOGC` unless a row says otherwise. Each benchmark ran on a database of its own, dropped afterwards.

**Data.** `TestStreamBenchmark` seeds 30 sources with 50,000 ready items in the 3-day window plus 67,000 older ones published 73–167 hours ago, so 117,000 in the 7 days a simulation reads. Every item has a random 1,024-dim embedding; a tenth are in clusters of two and half have a summary. The bench person has 30 subscriptions, a taste, votes and events. The 20-rule set (`TestRulesBenchmark`) uses every kind of rule: signals, labels, topics on any source, type, language, source scopes, groups and `not`, with every action. Labels and topics on any source mean every candidate comes with its words, labels, type and language. The stream numbers are from three rounds on one seeded database: right after seeding, after a `CHECKPOINT`, and an hour later.

**Stream, in process** (40 runs per step, 100 for the whole rank):

| | p50 | p95 |
| --- | --- | --- |
| Candidates query, no rules | 71–84 ms | 80–152 ms |
| Scoring in Go, no rules | 10–12 ms | 14 ms |
| **Rank, all of it, no rules** | **96–100 ms** | **158–186 ms** |
| Same, `GOGC=400` / `GOGC=800` | 92 ms | 115 / 112 ms |
| Candidates query, 20 rules | 86–94 ms | 122–178 ms |
| Scoring in Go, 20 rules | 16 ms | 24–30 ms |
| **Rank, all of it, 20 rules** | **106–120 ms** | **198–200 ms**; 123 ms with `GOGC=400` |

**The in-process p95 tail is garbage collection.** The candidates query's p95 stays around 80–100 ms in the same runs. With the collector running less often, the rank p95 falls to 112–115 ms. Each rank allocates about 34 MB: 38,858 candidates, each copied once out of the scan chunks, plus the scored and sorted copies in `rank.Rank`. The live heap is small, so at the default `GOGC` nearly every request triggers a collection. Phase 3 left `GOGC` to deployment (phase 8), so it is still at the default.

**Stream and rules through HTTP** (`TestStreamHTTPBenchmark`, cache miss, 100 runs, Inertia JSON):

| | right after seeding | after `CHECKPOINT` | an hour later | an hour later, `GOGC=400` |
| --- | --- | --- | --- | --- |
| `GET /stream`, 0 rules, p50 / p95 | 99 / **176** ms | 97 / **131** ms | 94 / **166** ms | 94 / **130** ms |
| `GET /stream`, 5 rules | 110 / **141** ms | 105 / **122** ms | 107 / **134** ms | 103 / **125** ms |
| `GET /stream`, 20 rules | 118 / **150** ms | 116 / **141** ms | 112 / **133** ms | 114 / **147** ms |
| `GET /rules`, 20 rules, counts not cached | 111 / 127 ms | 104 / 147 ms | 108 / 126 ms | 106 / 132 ms |

D1's targets (p95 < 150 ms for 0 and 5 rules, up to 180 ms accepted for 20) were met in two of the four rounds for 0 rules. They were met in every round for 5 and 20 rules. Two runs at the default `GOGC` missed 150 ms for 0 rules, at 166 and 176 ms. The p50 is 94–118 ms everywhere.

**Simulation and the agent** (7 days, 117,000 items):

| | p50 | p95 |
| --- | --- | --- |
| Simulate a rule, cold (nothing read before; in process / HTTP bench) | 273–297 ms | 323–474 ms |
| Simulate on stories read, narrow rule (hide hype above 80: ~7,800 stories; the bench person already hides above 90) | 10 ms | 15 ms |
| Simulate on stories read, broad rule (hype above 30, ~49,000 stories) | 44–47 ms | 51–59 ms |
| **`POST /agent/messages` quick answer, 1 s after the Agent opened for the story** (HTTP, 17 runs) | **68–76 ms** | **81–98 ms** |
| The 3 rules of one answer simulated cold, one after the other | 305–322 ms | 354–423 ms |

Opening the Agent for a story reads the 7 days ahead in the background, and the quick answer then simulates on what was read. A cold simulation, such as a written message on the Agent page opened without a story, is still above 300 ms at p95.

**Label backfill**: fake keyword labeller, 2,000 stories: 332–382 stories/s on the 117,000-item seed. Database writes dominate; the trusted labels are rewritten per item. **Laya as labeller** was measured once in the first round: 15 labels per call, 20 real articles from the dev database, run while other benchmarks were running. It took p50 7.4 s and p95 34.9 s per article, which is far too slow for the labels task on this CPU.

**Stats** (`TestStatsBenchmark`, seeded in 54 s): 50 sources with 30 stories a day for a year (547,500 ready items, scored). A heavy reader follows all 50 for a year, with **2,025,750 events** and 4,000 votes. 1,000 more people follow 30 sources each for 40 days. The first rollup covers a year for everyone and ran through the job, in batches of 200 people × 7 days. It took **3 min 2 s** (5 min before) and wrote 1,138,425 rows.

| | p50 | p95 |
| --- | --- | --- |
| **`GET /stats?period=7d`** (heavy reader, HTTP, Inertia, deferred props loaded) | **61 ms** | **72 ms** |
| **`GET /stats?period=30d`** | **65 ms** | **73 ms** |
| **`GET /stats?period=all`** (a year of rollups) | **127 ms** | **148 ms** |
| Live query of today, heavy reader (in process) | 55 ms | 63 ms |
| Rolled-up rows: 7 / 30 / 400 days | 1.3 / 4.7 / 63 ms | 2.3 / 5.7 / 78 ms |
| Rollup of one day for 1,001 people | 4.1–4.7 s | 5.0 s |

All are within the 200 ms target, with Arrived following the stream (D6) and reading and votes bounded to the window.

## What the product owner should look at

1. **Stream p95 and `GOGC`** (Benchmarks): p50 is 94–118 ms. At Go's default `GOGC`, the p95 for 0 rules missed 150 ms in two of three rounds, at 166 and 176 ms. The tail is garbage collection: in the round with `GOGC=400`, all three were under 150 ms (130/125/147 ms), and the in-process rank p95 fell to 115 ms. Setting `GOGC` (or `GOMEMLIMIT`) is the phase 8 deployment decision; measure once on production-like hardware with more `shared_buffers` than the dev container's 128 MB.
2. **Cold simulations**: a proposal with nothing read ahead (the agent page opened without a story, then a written message the model answers within a fraction of a second) costs one read of 7 days, about 0.3 s at p50 here. With the read-ahead every path we measured is well under 300 ms.
3. **The labeller model** (decision 2) and **the agent's model** (D3): try a larger agent model in an eval (`AGENT_MODEL`).
4. **Stats by arrival** (D6): Arrived now follows the stream; a new account sees the stream window's stories on its subscription day.
5. The quick-answer wording and thresholds (decision 13), and whether Not my topic should also offer topic rules from words when a story has no labels.
6. Only the fake API has talked to the agent: please try it once with a key (`NEWSGEISTER_ANTHROPIC_API_KEY`, `make worker` for the agent worker).

## How to test it

```sh
make start && make laya        # Postgres, MinIO, Mailpit; Laya scores without a key
go run . migrate
make dev                       # web, worker (all queues incl. agent and labels), agent worker, Vite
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
- Benchmarks: `STREAM_BENCH_DATABASE_URL=…/newsgeister_bench go test ./tests/feature -run 'TestStreamBenchmark$|TestRulesBenchmark$|TestStreamHTTPBenchmark$' -v` (in that order: the first seeds), `STATS_BENCH_DATABASE_URL=…/newsgeister_stats go test ./tests/feature -run TestStatsBenchmark -v -timeout 60m`, `LAYA_LABELS_DATABASE_URL=… go test ./tests/feature -run TestLayaLabellerBenchmark -v` (empty databases of their own; drop them afterwards).

## Known limitations and follow-ups

- **No real model run**: the agent and the LLM labeller ran only against a fake Messages API (through the real SDK) and the keyword fake. Prompt quality, prompt caching hits and the fallbacks are untested against the real API.
- **Stream p95 at the default `GOGC`** misses 150 ms for 0 rules in some runs, at 166–176 ms. The cause is garbage collection: each rank allocates about 34 MB. Fewer copies of the candidates in `StreamCandidates` and `rank.Rank`, or `GOGC=400` in deployment, removes the tail.
- **A cold simulation is above 300 ms at p95**; the agent reads the stories ahead, so proposals usually find them read.
- **Shared simulations are per process**: with several web processes behind a balancer, a quick answer may land on one that didn't read ahead (it then reads once, cold). Stories that arrive within the 2 minutes of sharing are not in that answer's numbers.
- **Laya is too slow as a labeller** (seconds per article); without a key there are no labels for tiles or rules.
- **Your rules counts start at creation**, so a new rule reads "would hide 0 stories since" until stories arrive.
- **Stats after unsubscribing**: a source dropped or paused within 8 days leaves the days recounted after that; older days are frozen and keep it. A story that joins a cluster after its day was rolled up keeps its old count until the day is recounted.
- **Labels that fail for good**: after six hours of retries a story keeps no answer for the labeller's labels until a backfill of one of them asks again.
- **The daily message cap uses UTC days.**
- **The agent's conversation list**: the page shows the latest conversation via its URL only; there is no list of earlier conversations (they expire after 30 days anyway).

## Review findings and fixes

An independent review found the points below; the coordinator's decisions D1–D7 settle the larger ones. All are fixed on this branch except where a number says otherwise (Benchmarks).

- **F1 Quick answers counted toward the daily cap.** They are stored as choices; only messages sent to the model count (`store.ModelMessagesSince`). `TestQuickAnswersDontCountTowardTheDailyCap`, `TestAgentMessagesHaveADailyCap`.
- **F2 A reply could stay "pending" for good.** The reply job has a failure hook, and a turn deadline below the job timeout; the notice and state are written with `context.WithoutCancel`; Send treats a pending reply older than the timeout as failed; a failed dispatch ends the reply with a notice. `TestAFailedReplyJobEndsWithANotice`, `TestAReplyThatNeverCameDoesNotBlockTheConversation`, `TestAFailedReplyBecomesANoticeNotAMadeUpAnswer`.
- **F3 A proposal applied twice at once made two rules.** Apply marks the proposal applied with `update … where not applied returning` under a per-person lock that also guards the 50-rule cap and the label limits; an identical rule is refused. `TestAProposalAppliedTwiceAtOnceMakesOneRule` (concurrent).
- **F4 Label merges didn't last.** A merge now rewrites, in one transaction, the labellers' answers (`item_labels.labels`/`checked`) and the stories' trusted labels and checked labels, re-points labels merged into the merged one (so every merged label points straight at a label in use), and renames the label in rules; `SaveLabels` maps a late answer for a merged label to its target; a merged label can't be merged again. `TestAMergeLastsThroughRelabellingAndLaterMerges` (merge, re-label, a late answer, a second merge: the rule still hides).
- **F5 Control characters and packed text.** The `chr(30)`/`chr(31)` packing is gone (D1); C0 control characters and DEL are taken out of titles, authors, feed text, article text and summaries when stored (`domain.CleanLine`, `domain.CleanText`). `TestCleaningTakesOutControlCharacters`.
- **F6 The prompt delimiter could be closed by the article.** Each turn wraps article text in a delimiter named with a random code (`untrusted_article_<code>`); anything resembling a delimiter tag, in any case, with spaces, attributes or a code, is taken out of the text first. `TestUntrustedTextCannotCloseOrOpenADelimiter`, `TestEachTurnHasItsOwnDelimiter`, and the prompt-injection test `TestAnArticleCannotMakeTheAgentApplyAnything`.
- **F7 Simulation above 300 ms on realistic data.** The stories are read once per answer and shared per person for 2 minutes; opening the Agent for a story reads them ahead in the background, and a reply reads them while the model thinks. A simulated rule rescores only the candidates it matches and ranks only their clusters again (`rank.Base`), a few milliseconds for a narrow rule. A quick answer a second after the Agent opened is well under 300 ms; a cold simulation (nothing read before) is still above it (Benchmarks).
- **F8 Your rules counts.** One read of the candidates and one pass for all rules not cached (`rank.Reach`); each count cached per rule and the person's settings, without the generation, so a change recounts only that rule. The definition is now "would hide N" per rule, on its own, without the other rules: overlapping hide rules both count a story (no more "hid 0"). Documented in `docs/how-to/agent.md` and on the page. `TestReachCountsEachRuleOnItsOwn`.
- **F9 Stream speed** (D1), **F10 labelling blocked readiness** (D5), **F11 Stats arrivals** (D6): below.
- **F12 Label work was invisible to the person.** Proposals and Your rules say "checking the last 7 days: N of M stories" while a backfill runs, and "waits for labelling" without a trusted labeller. `TestYourRulesShowLabelWorkAndARuleOnALabelTurnedOffMatchesNothing`, `TestWithoutALabellerLabelRulesWaitAndNoStoryGetsLabels`.

Nits:

- `applied()` matches the rule by its index in the set (`RuleEffect.Index`), not by name; identical rules are refused.
- A rule naming a label an admin turned off says "label … turned off: matches nothing until it is back on" in Your rules and is left out of the stream, simulations and counts (`store.StoredRule.Applies`), instead of half-matching older stories.
- `FlaggedCandidates` counts distinct readers. Dead code removed (`Store.summaries`, `LatestConversation`, `ActiveLabelKeys`, `OpenEvalFlags`, `EvalFlag`).
- Agent: earlier proposals go back to the model; a reply cut off at `max_tokens` becomes a notice; tool errors reach the model as generic text; `lower()` is rune-safe; long source names are shortened in quick-answer rule names; AI quick-answer thresholds start at 60; explanations say that "not" of a signal doesn't match unscored stories.
- Frontend: `.app-rule__explanation` defined once; no px flex basis in the rule rows; PeriodBars puts spans, not divs, inside its buttons; "Tell the agent" is a link (`IconButton href`, an Inertia visit inside the shell); proposal keys use the id.
- `DELETE /rules/{rule}` is throttled like PATCH (60 a minute). Import grouping in `bootstrap/app.go` fixed. `eval_flags.user_id` is set to null after 30 days (`agent.prune`).

Claims of the first round that were wrong:

- Decision 12 said quick answers don't count toward the cap; they did. Now they don't (F1).
- "Tags inside the article are taken out": only the exact tag was; variants passed. Now a random delimiter per turn, and every variant is taken out (F6).
- "The simulation is within its 300 ms": measured on a seed with only the 3-day window. On realistic data a cold simulation is 270 ms at p50 and well above 300 at p95; with the stories read ahead a quick answer is well under it (Benchmarks).
- "Merge moves rules and stories": stories lost the label again when labelled anew. Now durable (F4).
- "Backfill progress visible": only on /admin/labels. Now also to the person (F12).
- The benchmarks ran on the 3-day seed only. All numbers below are re-measured with the older rows present.

## Decided by the coordinator

- **D1 Stream speed.** Per item, `items.match_words` holds the normalized title and summaries (refreshed when an item gets ready or a summary is saved); trusted labels, type and language are plain columns (no packing). The query selects words only for sources whose subscription has topics or that a rule reads, and content only for the sources it is needed for. `item_enrichments` carries `source_id` and `window_at` (kept by triggers) with the index `item_enrichments_window_index`, so rows outside the window are not read; the enrichment columns are worked out in a subquery so the embeddings don't travel through the join; rows are scanned without copying. A candidate cache across visits was not needed for the stream. Numbers are under Benchmarks. At p50 every target is met. At p95, 5 and 20 rules met them in every round; 0 rules met them in one of three rounds at the default `GOGC` (131 ms; 166 and 176 ms otherwise), and in the round with `GOGC=400` (130 ms). The tail is garbage collection (about 34 MB allocated per rank), and `GOGC` is a phase 8 deployment decision.
- **D2 No double labels.** The LLM scorer's rubric answers are kept as its labels (`enrich.Pipeline.rubricLabels`); the labeller asks only the labels no trusted labeller has answered (`CheckedLabels` over all trusted labellers). A story's trusted labels are the union of the trusted labellers' answers. Only `llm-*` labels are trusted. `TestTheLabellerAsksOnlyTheLabelsTheScorerDidntAnswer`.
- **D3 Agent model and cost.** The default agent model in `internal/ai/defaults.json` at medium effort; `AGENT_MODEL` stays configurable, and a larger model is the option to try in an eval. Daily cap 20 messages to the model. Prompt caching with the automatic top-level breakpoint for the agent; the scorer and labeller cache their fixed questions with a breakpoint before the article. `ai_calls` logs cache reads and writes, and costs price them. Server-side refusal fallbacks (`fallbacks: default` with the fallback beta) for the agent and the LLM scorer; a refusal the fallback declines too becomes the notice.
- **D4 Key name.** `NEWSGEISTER_ANTHROPIC_API_KEY` first, then `ANTHROPIC_API_KEY`; documented in `.env.example`, `docs/how-to/scoring.md`, `docs/how-to/agent.md`, `docs/how-to/local-setup.md` and `docs/troubleshooting.md` ("The Anthropic key is set, but the app says Anthropic is disabled").
- **D5 Labelling doesn't block readiness.** `items.label` (`jobs.LabelItem`) runs on the `labels` queue after the item is ready; a failure is logged and retried for six hours and never fails the item, and a failed dispatch is only logged. A global label generation (`jobs.LabelsChanged`) is part of the stream's cache key: it moves when an admin turns a label off or on or merges one, when a backfill finishes, and at most once a minute while stories get labels. Turning a label back on starts its backfill. `TestALabellingFailureNeverHoldsUpOrFailsAStory`, `TestNewStoriesGetTheirLabelsFromTheLabellerInAJobOfTheirOwn`.
- **D6 Stats "arrived" follows the stream.** Arrivals come from subscriptions that aren't paused, ready items, and for a new subscription the stories of the stream window before it. Reading and votes count up to 8 days after the day (`store.StatsFreeze`), the days the rollup still recounts; older days are frozen. The `seen` and `voted` CTEs are bounded to the days' window, and `voted` breaks ties by item. The rollup runs in pieces of 200 people and 7 days. The definition is in `docs/how-to/agent.md` (Stats). `TestStatsCountWhatArrivedWasShownReadAndVoted` (window and paused subscriptions).
- **D7 Agent latency.** `laravel agent:work` (`worker agent`) works only the `agent` queue and checks every 0.25 s; `make worker` and `make dev` run it next to the main worker, which lists `agent` as a backstop; `docs/how-to/local-setup.md` has the production line.

### Accepted by the coordinator after the fix round

- **0-rule stream p95 at the default GC setting** (131–176 ms; 130 ms with `GOGC=400`). Accepted as a known issue. The query itself is well within budget; the tail is garbage collection. Phase 8 sets `GOGC` for production. Cutting the copies of the candidates in `StreamCandidates` and `rank.Rank` is a follow-up if the tail shows up in production.
- **Cold simulation p95 above 300 ms** (323–474 ms, p50 273–297 ms). Accepted. It only happens for a written message on the Agent page opened without a story; the quick answers people use most are read ahead and well below 300 ms.
- **Shared simulations live in one process.** Fine for one web process. Phase 8 checks this when it decides how many web processes run.
- **No real model has run yet.** Waiting for the Anthropic key under `NEWSGEISTER_ANTHROPIC_API_KEY`. Once it works: score about 20 items, check `/admin/costs`, ask the agent a few real questions and look at prompt quality, cache hits and the refusal fallback.
