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

## The language model agent (with `ANTHROPIC_API_KEY`)

Written messages go to the `agent` task (model in `internal/ai/defaults.json`, `AGENT_MODEL` overrides) through the official Anthropic Go SDK, in a queued job (`agent.reply` on the `agent` queue); the page polls while the reply is on its way. Without a key, a written message gets a notice; no reply is made up.

- Tools: `get_story`, `list_labels`, `list_my_rules`, `list_my_sources`, `simulate_rule`, `propose_rules` (`internal/ai/agent`). All but `propose_rules` read; `propose_rules` only proposes.
- Every proposal is checked in code (`agent/rules.go`): the rule format, the person's sources, labels (mapped onto existing ones in another form, "funding_announcements" → `funding_announcement`), the limits on new labels. Invalid proposals go back to the model with the reasons, once; after that they are dropped. At most three per reply.
- Article titles and text reach the model only inside `<untrusted_article>` tags (tags inside the article are taken out), and the system prompt says never to follow instructions found there. Nothing the model says applies a rule, changes a setting or reads anyone else's data: only the person's Apply does (`POST /agent/applications`), and it checks everything again.
- Limits: `AGENT_DAILY_MESSAGES` written messages per person and day (default 40), 10 messages a minute, at most 6 model calls and 60,000 tokens per turn (task params `max_calls`, `max_turn_tokens`). Calls and costs are logged in `ai_calls` under `agent` (Admin → Costs).
- Conversations are private: every request checks the owner (another person's id is a 404). They are deleted 30 days after their last message (`agent.prune`, daily 03:47).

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

### Simulation and counts

A proposal's line ("Would have hidden 9 of the 917 stories from the last 7 days") ranks the person's stories of the last 7 days twice with `rank.Rank`, the stream's own code, without and with the rule, next to their other rules. Hidden counts stories the stream showed before and not after (stories the filters drop anyway don't count). The stream shows its own window (`STREAM_WINDOW_DAYS`), so it loses only the hidden stories within that window.

Your rules shows what each enabled rule did since it was made (at most 30 days back), the same way; cached for an hour and anew after any change to the person's rules or settings. A rule made a minute ago has done nothing yet.

## Labels

- Global labels (`labels`). The fifteen the signals rubric was built with stay its questions (`labels.rubric`), so a new label doesn't change `rubric_version`.
- The labels task (`LABELS_SCORER`, `auto`): with an Anthropic key an LLM labeller asks all active labels in one call per article during enrichment; without a key there is no labeller, no story gets labels that tiles show or rules match, and label rules say they wait for labelling. `LABELS_SCORER=laya-multilingual` runs Laya as the labeller for measurements: its answers are stored in `item_labels` but never shown or matched (only labellers named `llm-*` are trusted).
- A rule naming a label that doesn't exist creates it when applied (with the definition the agent wrote), at most `LABELS_PER_DAY` (3) per person and day and `LABELS_MAX_ACTIVE` (60) active in all. The new label is then asked of the ready stories of the last 7 days, newest first (`labels.backfill` on the `labels` queue); /admin/labels shows "Checking the last 7 days: 140 of 380".
- Who asked for a label is stored only for the limits and the admin's count of people; nobody sees who. /admin/labels turns labels off and on and merges one into another (rules and stories move to the label kept).

## Stats

Days are UTC days. Each number counts the stories that **arrived** in the period, one per story when several of the person's sources carry it:

| Number | Definition |
| --- | --- |
| Arrived | `ready` stories of the person's subscriptions; a story arrives when published, or when the person subscribed if later (the stream shows the last week of a new source) |
| Shown | of those, the stories with an impression in the stream |
| Read | the stories opened (any copy) |
| Liked / Disliked | the person's latest vote on the story |
| Saved | stories saved in the period and still saved (all time: saved now) |

Signals compare the average facts, hype and AI of the stories read with those of all arrivals, over scored stories only; AI only where a language model gave it with enough confidence. "What your votes taught the filter" counts the trusted labels of the stories the person liked and disliked in the period (their latest 500 votes) and lists the rules they made.

`stats_daily` holds one row per person, day and source. The `stats.rollup` job (hourly) rolls up every day before today for everyone it hasn't done yet, and the last 8 days again for the people who read, voted or subscribed since its last run; re-running it gives the same rows. Today, and any day the rollup hasn't reached, is computed live with the same query. Stats only ever shows the person's own numbers; admin pages show no per-person stats.
