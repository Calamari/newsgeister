# Phase 4 – Agent, rules and stats (spec)

**Goal:** people can explain what they don't want, and see what the filter learned. The Agent proposes rules; the person applies them; `internal/rules` evaluates them deterministically in the ranking. Stats shows a person what arrived, what was shown, what they read and why.

**Read first:**
- `AGENTS.md` and `docs/architecture.md` (§3, §6, §7, §7.2, §7.3, §9).
- ADR 0004 and 0006, and `docs/planning/design-changes.md` (Agent, Stats).
- The design system README and the READMEs of `ChatBubble`, `ProposalOption`, `Composer`, `StatTile`, `FunnelChart`, `DailyBars`, `SignalCompare`, `DataTable` and `SegmentedControl`.
- The mock-ups `docs/designs/agent.png` and `stats.png`.
- The phase 2 and 3 result files, including the coordinator decisions and follow-ups.
- The Laravel Go skills, and the `claude-api` skill for tool use with the Anthropic SDK.

## Scope

### 1. Rule DSL (`internal/rules`, framework-free)
- **Format:** JSON, as in architecture §7.3: `name`, `enabled`, `when`, `scope`, `action`. Every rule has a `version` field so the format can change later.
- **Conditions:**
  - `all` / `any` / `not`;
  - signal comparisons (`facts`, `hype`, `ai` with `lt`/`lte`/`gt`/`gte`);
  - `label`, `type`, `source` and `language`;
  - `topic` (matched like subscription topics: labels and title/summary words).
- **Scope:** `sources: "any"` or a list of the person's sources.
- **Actions:**
  - `hide`;
  - `downrank` with a factor in 0.05–0.95;
  - `boost` with a factor in 1.05–3;
  - `always_show`.
- **Validation:** limits on depth, condition count and number of rules per person (e.g. 50). It names unknown labels (they become new labels, §2), and it gives errors a person can read.
- **Evaluation is pure and deterministic:**
  - A condition on a signal that is missing never matches.
  - An `ai` condition matches only AI values the hard filter trusts: an LLM scorer at or above the confidence threshold (phase 3 D2). Say so in the rule's explanation text.
  - A label condition matches only labels that pass the same rule as the tile chips (§2).
- **Precedence:** `always_show` beats `hide` and the Settings hard filters. `hide` beats ranking. `downrank` and `boost` multiply, and several of them stack, with the total clamped to 0.05–3.
- **Explanation:** every rule has a plain-language sentence in the voice rules ("Hide stories with AI above 80 and facts below 40, from any source"). It is generated from the JSON in code, never by the model, and is used on the cards, in "Your rules" and in "Why?".
- **Ranking:** apply rules in `internal/rank` before the score: hide and always_show first, then factors. Add the rule to the "Why?" line ("Your rule *Turn down funding announcements* ranked this lower"). The stream's p95 must stay under 150 ms with 20 enabled rules.

### 2. Labels from rules (global)
- **New labels:** a rule that names a label that doesn't exist yet proposes a new global label (name and one-sentence definition).
  - Before creating it, map the wording onto an existing label when one is close: by the LLM when a key is set, otherwise exact or normalised name only.
  - Labels are global and carry no creator in anything other users can see. Store the creator only for limits and admin review.
- **Classification:**
  - Make it its own task in the `internal/ai` gateway (`labels`): one call per article covers all active labels.
  - It is separate from the signals rubric, so adding a label doesn't change `rubric_version` or re-score signals.
  - New articles are classified in enrichment.
  - A new label gets a backfill over the last 7 days of ready items on its own queue (`labels`), newest first, with progress visible to the person ("Checking the last 7 days: 140 of 380").
- **Limits:** at most 3 new labels per person per day, and a global cap on active labels (config, default 60). Show an admin list `/admin/labels` with counts, creator count and disable/merge, built from the design system.
- **Trust (phase 3 follow-up):**
  - Label and type chips on tiles, and label conditions in rules, use only labels from the LLM labeller.
  - Laya's labels are stored but not shown or matched until the eval set shows they are good enough.
  - Without an Anthropic key there is no label labeller. Rules on labels are accepted but say "waits for labelling" and match nothing. Never fake output.

### 3. Agent (`agent.png`)
- **Entry points:**
  - A "Tell the agent" action on every stream tile and in Saved: the conversation is about that story.
  - The Agent item in the nav: a conversation without a story, e.g. "too much crypto".
- **Layout:**
  - Left: "You are talking about this story": a tile with signals and the "Why was it shown?" line (never mentions friends), then **Your rules**.
  - Right: the conversation (`ChatBubble`), proposals (`ProposalOption` with Apply), quick answers (`Chip`s) and the `Composer`.
- **LLM agent with key** (`agent` task in the gateway, tool use through the official SDK):
  - Tools: `get_story`, `list_labels`, `list_my_rules`, `list_my_sources`, `simulate_rule(rule)`, `propose_rules([...])`.
  - The model never applies anything. Every proposal goes through the DSL validator and the simulation before it is shown, and an invalid one is dropped or repaired in a second turn.
  - At most 3 proposals per turn, one of them may be "Just this one" (count as a dislike, no rule).
  - Each proposal card shows the generated explanation and the simulation line: "Would have hidden 9 of the 212 stories from the last 7 days", or "LifeLoop sent 72 stories last week. You read 1.".
- **Prompt injection:** article text and titles are untrusted data in the prompt, clearly delimited. Tools are read-only except `propose_rules`, and nothing the model says can apply a rule, change settings or reach another user's data. Test this with an article whose text tries to instruct the agent.
- **Without a key, the page still works** through deterministic quick answers, labelled as quick answers rather than as the agent talking. No fake model replies. The quick answers:
  - **Too much hype:** rules on hype for this source or for any source, with thresholds near the story's value.
  - **Looks machine-written:** an AI rule, with the trust note from §1.
  - **Not my topic:** a rule on the story's trusted labels or topic, or "Just this one" when there is none.
  - **The score seems wrong:** adds the story as a user flag to the eval candidates (phase 2 `/admin/eval`) with an optional note, and thanks the person. No rule.
  - **Bad source:** "Only strong matches from {source}", "Turn down {source}", or "Unsubscribe" (with confirmation).
- **Conversations:**
  - Stored privately (`agent_conversations`, `agent_messages`), visible only to their owner, and deleted after 30 days (scheduled).
  - Limit messages per person per day (config, default 40) and tokens per turn, and log costs in `ai_calls` under `agent`.
  - Rate-limit the endpoint.
  - Replies may stream or arrive after a short wait with a pending state. Don't hold a request open for long; follow the framework's pattern, e.g. a queued job with polling or live props.

### 4. Your rules
- Shown on the Agent page and reachable from Settings. Each rule:
  - its name (editable) and the explanation sentence;
  - an on/off `Checkbox` that takes effect on the next stream request (use the phase 3 cache generation);
  - "Made 2 December";
  - "hid 11 stories since", or "showed 4", "turned down 20": counted deterministically by evaluating the rule over the person's candidates since it was made (bounded to 30 days), with the count cached;
  - delete with confirmation.
- No rule editor beyond name, on/off and delete. Changes go through the Agent.
- **Simulation must match reality:** for the same items and settings, the simulation's "would have hidden N of M" equals what the stream then hides. Make this a test, and use the same code path for both.

### 5. Stats (`stats.png`)
- **Period:** 7 days, 30 days or all time (`SegmentedControl`), with real dates in the subtitle and no "sample data".
- **Definitions** (document them in the how-to and use them everywhere):
  - **Arrived:** ready stories of the person's subscriptions in the period, one per cluster.
  - **Shown:** stories with an impression.
  - **Read:** opened.
  - **Liked / Disliked:** the latest vote per story.
  - **Saved:** currently saved.
- **Tiles:** `StatTile` for Arrived ("from N sources"), Shown ("N% passed your filter"), Read ("N% of shown"), Liked, Disliked and Saved.
- **From arrival to vote:** a `FunnelChart` of Arrived → Shown → Opened → Voted.
- **Stories arrived and read per day:** `DailyBars`. In the 30-day and all-time views, group by week if the component needs it.
- **Signals:** `SignalCompare` of the average facts, hype and AI of what was read against all arrivals, over scored stories only, with the number of scored stories named. AI uses trusted values only.
- **What your votes taught the filter:**
  - "Showing you more / less": the labels and topics most associated with likes and dislikes (from the taste data and votes), trusted labels only;
  - the rules made with the agent;
  - a "Review with the agent" button.
- **By source:** a `DataTable` of Arrived, Shown, Read, Liked and Disliked, with a total row.
- **Rollups:**
  - A daily per-person, per-source table filled by a scheduled job from `events` and items. It is incremental and idempotent: re-running a day gives the same numbers.
  - Today is computed live.
  - All-time reads the rollups only.
- **Privacy:** stats are private, with no friend data and no other people's numbers. Admin pages don't show per-person stats either.

### 6. Phase 3 follow-ups
- Tile chips and rule labels use the LLM labeller only (§2).
- Add the "Tell the agent" tile action (§3).
- Stats replaces the "Coming soon" card for Stats, and Agent replaces its card.

## Tests
- **Rules, table tests:** the parser, validation errors, evaluation of every condition and action, precedence, missing signals, untrusted AI values and labels, and the explanation text.
- **Simulation equals stream:** a feature test that simulates a rule, applies it, then renders the stream and checks the hidden and shown counts and the order effects.
- **Agent with a fake LLM** (fixture server through the real SDK):
  - the tool loop;
  - invalid proposals dropped or repaired;
  - Apply creates the rule and changes the stream;
  - the prompt-injection article;
  - message limits;
  - another person's conversation gives 404.
- **Agent without a key:** every quick answer gives its proposals; "The score seems wrong" creates an eval user flag.
- **Labels:** a rule with a new label creates it (within the limits), the backfill job classifies with a fake labeller, chips only from the LLM labeller, and `/admin/labels`.
- **Stats:** rollup correctness against hand-computed fixtures, idempotent re-runs, today's live numbers, periods, and privacy (another person's stats can't be reached).
- No test reaches the network or needs Laya or provider keys.

## Benchmarks
- Stream with 20 enabled rules at 50k items in the window: p95 < 150 ms through HTTP, same method as phase 3.
- `simulate_rule` over 7 days for a person with 30 subscriptions: p95 < 300 ms.
- Stats page for a heavy reader (1 year of events, 50 sources, about 2M events in total), for 7 days, 30 days and all time: p95 < 200 ms. Also measure the rollup job for one day across 1,000 people.
- Label backfill throughput with a fake labeller, plus one real measurement with Laya if available (labels only).

## Done when
- A rule created in the Agent (or with a quick answer) changes the stream, and the simulation numbers match what then happens. Shown by a test and in the smoke run.
- Stats shows the smoke user's real numbers.
- Smoke screenshots of Agent (with a story, with proposals), Your rules and Stats at 1440 and 390 px are in `docs/planning/results/phase-04/`.
- The result file `docs/planning/results/phase-04-agent.md` follows the earlier result files.
