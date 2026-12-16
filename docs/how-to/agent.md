# Agent, rules, labels and Stats

The Agent turns "what is wrong with this story" into rules the stream applies; Your rules lists them; Stats shows what arrived and what the person did with it. Architecture §7.3; spec `docs/planning/phases/phase-04-agent.md`.

## See it locally

1. Sign in, subscribe to sources, open the stream (`docs/how-to/stream.md`).
2. On a tile, the agent button ("Tell the agent what is wrong with it") opens http://127.0.0.1:8000/agent?item={id}. Without a story, the Agent is in the side nav.
3. Pick a quick answer, apply a proposal, and reload the stream: it ranks with the rule from the next request.
4. Your rules: http://127.0.0.1:8000/rules (also linked from Settings and the Agent page). Stats: http://127.0.0.1:8000/stats.
5. Admins: http://127.0.0.1:8000/admin/labels, and "Flagged by readers" on http://127.0.0.1:8000/admin/eval.

## Quick answers (no language model)

Worked out in code from the person's own data (`agent/quick.go`); the page labels them "Quick answer, worked out without a language model". Each rule proposal carries its explanation and its simulation.

| Quick answer | Proposals |
| --- | --- |
| Too much hype | hide hype above a round value just below the story's (78 → 70) from its source; turn down that hype from any source; just this one |
| Looks machine-written | hide AI above that value (70 at most); turn it down from the source; just this one. Says when no language model rated the story's AI with enough confidence: then the rule can't catch it |
| Not my topic | turn down each of the story's labels from the language model labeller (up to two); just this one. Without such labels only "just this one" |
| The score seems wrong | no rule: the story goes to the eval as a reader flag; the next message in the conversation becomes the flag's note |
| Bad source | only strong matches from the source; turn it down; unsubscribe (asks first). Each says what the source sent last week and how much was read |

"Just this one" dislikes the story, like the tile's dislike.

## The language model agent (with an Anthropic key)

The key is read from `NEWSGEISTER_ANTHROPIC_API_KEY`, then `ANTHROPIC_API_KEY` (the first that is set wins). Written messages go to the `agent` task (model and medium effort in `internal/ai/defaults.json`, `AGENT_MODEL` overrides the model) through the official Anthropic Go SDK, in a queued job (`agent.reply` on the `agent` queue); the page polls while the reply is on its way. Without a key, a written message gets a notice; no reply is made up.

- The `agent` queue is checked about every 0.25 s by the agent worker (`laravel agent:work`, run by `make worker` and `make dev`; in production `worker agent --sleep=250ms`, `docs/how-to/local-setup.md`), so a reply doesn't wait seconds for a worker to look.
- Prompt caching: each call has two cache breakpoints. One is after the system prompt: the tools and the system prompt (about 2,000 tokens, the same for everyone) are read from the cache by the first call of any conversation. The other is the automatic one on the last block: the next call of the turn reads the turn so far. `ai_calls` logs the cache reads and writes of every call next to the other tokens, and Admin → Costs prices them. `TestANewConversationReadsTheSystemPromptFromTheCache` measures the first breakpoint against a fake API that keeps a prompt cache.
- Replies are plain text. The system prompt asks for short paragraphs without Markdown. It also asks the model not to repeat the proposal and rule cards (the page shows them) and not to mention internal ids such as source ids. As a safety net, the server takes `**`, `__` and a `#` heading mark at the start of a line out of a reply before it is stored, and out of older replies when they are shown (`agent.Plain`). This is not a Markdown renderer: lists and links stay as the model wrote them.
- A model the API doesn't know (404 `not_found_error`, for example a typo in `AGENT_MODEL` or a retired model) ends the reply with the notice "The assistant is unavailable right now. The quick answers still work." and no retry. `/admin` warns "The configured agent model is unavailable" while such answers came in the last hour (`docs/how-to/admin.md`).
- Server-side refusal fallbacks are on (task param `fallbacks: "default"`): a request the model declines is answered by the fallback model where the category allows it; one the fallback declines too becomes the notice "The agent can't help with that".

- Tools: `get_story`, `list_labels`, `list_my_rules`, `list_my_sources`, `simulate_rule`, `propose_rules` (`internal/ai/agent`). All but `propose_rules` read; `propose_rules` only proposes.
- Every proposal is checked in code (`agent/rules.go`): the rule format, the person's sources, labels (mapped onto existing ones in another form, "funding_announcements" → `funding_announcement`), the limits on new labels. A new label comes with an English title and definition; once the rule is applied, `jobs.TranslateLabel` writes them in the app's other languages (ADR 0013). Invalid proposals go back to the model with the reasons, once; after that they are dropped. At most three per reply.
- Article titles and text reach the model only inside delimiter tags named with a random code that changes every turn (`untrusted_article_<code>`), which the article can't know or close; anything in the article that looks like such a tag, in any case or spelling of spaces, is taken out, and control characters were taken out when the item was stored (`domain.CleanText`). The system prompt says never to follow instructions found inside them (a test feeds the model an article that tries to make it apply a rule). Nothing the model says applies a rule, changes a setting or reads anyone else's data: only the person's Apply does (`POST /agent/applications`), and it checks everything again.
- Limits: messages to the language model per person and UTC day, by plan: `AGENT_DAILY_MESSAGES_FREE` (default 20; the old `AGENT_DAILY_MESSAGES` still sets it) and `AGENT_DAILY_MESSAGES_PAID` (default 100). A plan change counts from the next message. Quick answers and the note after "The score seems wrong" don't go to the model and don't count toward it; every message, quick answers included, counts toward 10 a minute. At most 6 model calls and 60,000 tokens per turn (task params `max_calls`, `max_turn_tokens`). Calls and costs are logged in `ai_calls` under `agent` (Admin → Costs).
- Conversations are private: every request checks the owner (another person's id is a 404). They are deleted 30 days after their last message (the daily purge `privacy:prune` at 03:17, see `docs/how-to/accounts.md`).

## Rules

Stored per person in `rules` (`dsl` is the JSON below), at most 50.

```json
{ "version": 1, "name": "Turn down funding announcements", "enabled": true,
  "when": { "all": [ { "label": "funding_announcement" }, { "signal": "hype", "gt": 60 } ] },
  "scope": { "sources": "any" },
  "action": { "type": "downrank", "factor": 0.3 } }
```

- Conditions: `all`, `any`, `not`; `signal` (`facts`, `hype`, `ai`) with `lt`, `lte`, `gt`, `gte` (1–100); `label`; `type`; `source`; `language`; `topic` (matched like subscription topics: a label of the same words, or the words in the title or summary). An empty `when` is every story. At most 4 levels and 12 conditions.
- Scope: `"any"` or a list of the person's source ids.
- Actions: `hide`, `downrank` (factor 0.05–0.95), `boost` (1.05–3), `always_show`.
- Precedence: always show beats hide and the Settings filters (and "only strong matches"); hide beats ranking; factors multiply and stay within 0.05–3 together.
- A missing value never matches, and "not" of a missing value doesn't either. AI counts only where a language model gave it with enough confidence (the explanation says so); labels count only from the language model labeller.
- Explanations are generated in code (`rules.Explain`): "Hide stories with AI above 80 and facts below 40, from any source."
- "Why?" names the rule: "Your rule “Turn down funding announcements” ranked this lower."

### Simulation

A proposal's line ("Would have hidden 9 of the 917 stories your stream showed in the last 7 days") ranks the person's stories of the last 7 days as the stream does (`rank.Base`), without and with the rule, next to their other rules. M is the number of stories (one per cluster) the stream showed without the rule; hidden counts those it no longer shows with it. Stories the filters drop anyway don't count. The stream shows its own window (`STREAM_WINDOW_DAYS`), so applying loses only the hidden stories within that window.

The stories are read once per person and shared for `STREAM_SIMULATION_TTL` (2 minutes) by the proposals of the agent: opening the agent for a story reads them in the background while the person reads and chooses, and a written message reads them while the model thinks (`stream.WarmSimulator`, `stream.SharedSimulator`). A shared read is dropped as soon as the person's rules, settings or subscriptions change (their stream generation) or the labels do (the label generation). Each simulated rule scores again only the stories it matches and ranks only their clusters again.

### What Your rules count

Each enabled rule shows what it **would do on its own**: "would hide 11 stories since", "would turn down 40 stories in the last 7 days", "would show 3 stories … that your settings hide". The count is over the stories of the person's stream since the rule was made, at most 7 days back, ranked with the Settings filters but **without the person's other rules**, one per cluster. So two rules that hide the same story both count it, and a rule's count doesn't change when another rule is added or switched off. All rules not cached are counted in one pass over the stories (`rank.Reach`); each count is cached for an hour under the rule and the person's settings, so adding or changing one rule counts only that rule again.

Next to the count, a rule says what its labels wait for:

- "checking the last 7 days: 120 of 900 stories" while the labeller asks a new label of the stored stories (the same shows on the proposal);
- "waits for labelling: without a language model labeller no story has labels yet";
- "label “Coin hype” turned off: matches nothing until it is back on". A rule naming a label an admin turned off is left out of the stream, the simulations and the counts until the label is on again.

## Labels

- Global labels (`labels`). The fifteen the signals rubric was built with stay its questions (`labels.rubric`), so a new label doesn't change `rubric_version`.
- Each label is asked once per story. With an Anthropic key the language model scorer answers the rubric's fifteen labels as part of the signals, and those answers are kept as its labels. The labeller (`LABELS_SCORER`, `auto`) then asks only the other active labels, in one call per story, in a job of its own (`items.label` on the `labels` queue) after the story is ready: labelling never holds a story up or fails it. A failed call is logged and retried for up to six hours; after that the story has no answer for those labels until the next backfill. Without a key there is no labeller and no language model scorer, so no story gets labels that tiles show or rules match, and label rules say they wait for labelling. `LABELS_SCORER=laya-multilingual` runs Laya as the labeller for measurements: its answers are stored in `item_labels` but never shown or matched (only labellers named `llm-*` are trusted).
- A story's trusted labels (`item_enrichments.trusted_labels`, what tiles and rules read) are the union of the trusted labellers' answers, and `labels_checked` the labels they answered.
- The stream caches rankings under a global label generation (`jobs.LabelsChanged`): it moves when an admin turns a label off or on or merges one, when a backfill finishes, and at most once a minute while new stories get labels.
- A rule naming a label that doesn't exist creates it when applied (with the definition the agent wrote), at most `LABELS_PER_DAY` (3) per person and day and `LABELS_MAX_ACTIVE` (60) active in all. The new label is then asked of the ready stories of the last 7 days, newest first (`labels.backfill` on the `labels` queue). Its progress shows to the person on the proposal and in Your rules ("checking the last 7 days: 140 of 380 stories") and to admins on /admin/labels. Turning a label back on starts its backfill again.
- Who asked for a label is stored only for the limits and the admin's count of people; nobody sees who, and labels carry no creator for anyone else.
- /admin/labels turns labels off and on and merges one into another. A merge is for good, in one transaction: rules naming the merged label name the kept one; the labellers' answers (`item_labels`) and the stories' trusted labels for it become answers for the kept label; labels merged into it earlier now point at the kept label too; and an answer for the merged label that arrives later (a call asked before the merge) counts for the kept one. So a story keeps matching the rule after it is labelled again. A merged label can't be merged again.

## Stats

Days are UTC days. Each number counts the stories that **arrived** in the period, one per story when several of the person's sources carry it:

| Number | Definition |
| --- | --- |
| Arrived | what reached the person's stream: `ready` stories of the sources they follow and haven't paused, as the stream's candidates. A story arrives when published, or when the person subscribed if later, for the stories of the stream window (`STREAM_WINDOW_DAYS`) before the subscription; older ones never reached the stream. The Settings filters and rules don't change Arrived: they decide what is Shown |
| Shown | of those, the stories with an impression in the stream |
| Read | the stories opened (any copy) |
| Liked / Disliked | the person's latest vote on the story |
| Saved | stories saved in the period and still saved (all time: saved now) |

Signals compare the average facts, hype and AI of the stories read with those of all arrivals, over scored stories only; AI only where a language model gave it with enough confidence. "What your votes taught the filter" counts the trusted labels of the stories the person liked and disliked in the period (their latest 500 votes) and lists the rules they made.

`stats_daily` holds one row per person, day and source. The `stats.rollup` job (hourly) rolls up every day before today for everyone it hasn't done yet, and the last 8 days (`store.StatsFreeze`) again for the people who read, voted or changed their subscriptions since its last run, in pieces of 200 people and 7 days; re-running it gives the same rows. Reading and votes count for a day's stories up to 8 days after it; older days are frozen and never recounted. A day is counted with the subscriptions as they are when it is rolled up for the last time: a source paused or dropped within those 8 days drops out of the days recounted after that, and stays in older ones. Today, and any day the rollup hasn't reached, is computed live with the same query. Stats only ever shows the person's own numbers; admin pages show no per-person stats.
