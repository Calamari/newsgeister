# Real model check: scoring, summaries, labels, fallbacks, budget, agent and eval with the Anthropic key

Run on 12 December 2026 on the dev setup (Postgres on 5436, Laya in `newsgeister-laya-1`, Mailpit), branch `claude/dazzling-dijkstra-j0pfjs`, with the key in `NEWSGEISTER_ANTHROPIC_API_KEY`. Until now every model path had run only against fakes and fixture servers (phase 2 and phase 4 results). Model choices were left as configured in `internal/ai/defaults.json`: the LLM scorer (`llm-sonnet`) and the agent use the Sonnet-tier model, summaries and the labeller the Haiku-tier one. Below, "the scorer" is `llm-sonnet`.

**Total spend: about US$0.89** (US$0.69 logged in `ai_calls`, plus about US$0.20 of probe calls made from throwaway tests outside the app, which the app doesn't log). Two bugs were found and fixed; see Bugs.

## What ran

| Check | How | Result |
| --- | --- | --- |
| Connectivity | One call through `ai.Gateway.Do` and `ai.NewAnthropic` (built with `option.WithoutEnvironmentDefaults()`, so the sandbox's `ANTHROPIC_BASE_URL` is not read) from a throwaway test | Answered "pong" in 415 ms, 18 in / 4 out tokens |
| Scoring and enrichment | `scoring:backfill --since=2d --limit=…` (one item per source, round robin), worked by `worker --queue=enrich-preview,enrich`, `--queue=summaries,shadow` and `--queue=labels` | 32 items scored by the scorer through the queues (20 in the main run, then 12 to check the cache fix), 32 summaries, all stored |
| `/admin/costs` | Signed in as a dev user made admin for the check | Every call listed per day, task and model, with tokens, cache reads and writes, cost and p95 latency |
| Error fallback | `AI_CONFIG_FILE` with a made-up model name for the scorer; `SUMMARY_MODEL` with a made-up name | See Fallbacks |
| Cut-off fallback | `AI_CONFIG_FILE` with `max_tokens: 50` for the scorer | Two cut-off answers, then Laya scored the item |
| Daily cap | `AI_DAILY_BUDGET_USD=0.5` (the day had spent US$0.58) for the workers and for `make eval` | Paid calls refused, Laya not |
| Agent | Playwright on `/agent` as `smoke_reader`; web server, `worker agent` | 8 messages to the model in 3 conversations, one rule applied; daily cap checked with `AGENT_DAILY_MESSAGES_FREE=7` |
| Eval | `make eval SCORER=llm-sonnet SPLIT=dev`, and `make eval SCORER=laya-multilingual SPLIT=dev` for a run on the same split | See Eval |

The 14 `items.enrich` jobs that had waited in the queue since 11 December (13 Nature items, one other) were past their 6-hour `RetryFor` and failed at once when the worker started, as designed (`failed_step = enrichment`). Two of those items were used for the fallback checks below.

## Scoring, summaries and labels

Every scored item went `ready` with `item_enrichments.scorer = llm-sonnet`, a row in `item_scores` with the raw answer, the route `auto` (no item went to review; mean lowest confidence 0.62), labels in `trusted_labels` and `labels_checked`, and a summary in `item_summaries` in the item's language. Items that had no embedding got one from Voyage. The labeller made one call: for the item scored by the Laya fallback, it asked all fifteen labels, because Laya's labels aren't trusted. For the other items it had nothing to ask, since the scorer's answers to the rubric's fifteen labels are its labels.

Five spot checks (scores on 1–100; level answers map to 1, 26, 51, 75, 100):

| Item | Scorer's values | Summary (excerpt) |
| --- | --- | --- |
| 21 heise, "Erste SSDs werden günstiger" | facts 75/51, hype 1, AI 8, report, economy + technology | "Bei einigen SSDs mit Kapazitäten bis 1 TByte sind die Preise im November und Dezember deutlich gesunken, teils um 10 bis 25 Prozent." |
| 263 tagesschau, Putin's annual press conference | facts 75/75, hype 1, AI 5, report, politics | "Putin zeigte sich bei seiner jährlichen Pressekonferenz überzeugt, dass Russland den Donbass vollständig erobern werde …" |
| 697 Ars Technica, "The 2027 Rivian R2 more than lives up to the hype" | facts 100/51, hype 26, AI 4, **review**, technology | "Rivian's 2027 R2 electric midsize SUV is reviewed as a strong follow-up to the R1, with the Performance version offering 656 hp …" |
| 972 TLDR Tech newsletter | facts 75/51, hype 26, AI 21, other, technology | "Google is embedding its Gemini agent in Workspace apps and launching personal and team "minis" agents …" |
| 767 Übermedien, a court rules that a newspaper disguised ads as articles | facts 51/51, hype 1, AI 4, report, **no label** | "Das Landgericht Düsseldorf hat entschieden, dass das „Handelsblatt" bezahlte Werbetexte zu deutlich als redaktionelle Artikel gestaltet hat." |

The values are plausible. Types and labels fit; the only miss is 767, a media story that "culture" (which names media) would have fit. For comparison, Laya's shadow scores of the same items: item 1 (a LinkedIn data export story) AI 100 and 13 of 15 labels yes; 263 type listicle and 13 labels; 972 AI 89 and all 14 non-sport labels. Summaries are factual and in the article's language. Several run to two long sentences, more than the "one or two short sentences" the prompt asks for. Item 543's summary contains "Der Artikel sieht sie als …", which the prompt discourages.

The scorer's output is 510 tokens on every call (512 once): at low effort it doesn't think, and the structured answer to the 21 questions has nearly the same length every time.

## Costs per path

From `ai_calls` for this check (all on 12 December):

| Path | Calls | Cost | Per successful call | Notes |
| --- | ---: | ---: | ---: | --- |
| Scorer, before the cache fix | 29 (2 cut off on purpose) | $0.515 | $0.0189 | 4,344-token question prefix written to the cache on 22 of 27 calls |
| Scorer, after the cache fix | 6 | $0.055 | $0.0091 | prefix read from the cache on 6 of 6 |
| Summaries | 32 | $0.010 | $0.0003 | no caching (the prompt is below the minimum) |
| Labeller | 1 | $0.0006 | | all 15 labels for the fallback item |
| Embeddings | 2 | $0.0001 | | |
| Agent | 16 (8 messages) | $0.069 | $0.0043 a call, about $0.009 a message | |
| Eval, scorer, dev split | 4 | $0.045 | $0.0113 | first call wrote the cache, the other three read it |
| Laya (fallback, eval) | 5 | $0 | | never counted against the cap |

At the fixed rate, scoring with summaries costs about **US$0.0095 an item**: roughly US$9.50 for 1,000 new items a day, against US$19 before the fix. A long article costs more: item 332, with 9,153 uncached input tokens, cost US$0.024 even with the cache hit.

## Prompt caching

| Path | Calls that read the cache | Share of prompt tokens from the cache |
| --- | --- | --- |
| Scorer, first 20 items (before the fix) | 2 of 20 | 16 % (over all 29 calls before the fix) |
| Scorer, after the fix | 6 of 6 | 71 % |
| Eval (after the fix) | 3 of 4 (the first wrote it) | 55 % |
| Agent | 13 of 16 | 68 % |
| Summaries | 0 (by design) | 0 % |

**Before the fix** the scorer's cache almost never hit, because the answer schema changed on every call (Bugs, 1). A controlled run of six identical calls read the cache once with the old code and six times with the fix.

**Agent**: within a turn, each call reads what the previous call wrote, as designed (for example, reads of 4,237 → 4,750 → 4,933 tokens over a four-call turn). The first call of a new conversation reads nothing: the only cache breakpoint is on the last block, so the system prompt and tools (about 2,000 tokens, the same for everyone) are only ever cached together with a conversation. See Recommendations.

## Fallbacks

- **A model error** (a made-up model name for the scorer): the API answers 404, which the gateway doesn't retry. `failIfPermanent` fails the job at once (one row in `failed_jobs`, one `ai_calls` row with the error and no cost). The item was already `ready` with Laya's values, so it kept them. A new item in `extracted` would become `failed` with `failed_step = enrichment`, recoverable with `scoring:backfill --failed`. **It does not fall back to Laya**: the fallback is only for unusable answers (refusals, cut-off or malformed answers). See Recommendations.
- **A cut-off answer** (scorer `max_tokens` 50): two attempts, each logged with its error ("the answer was cut off at max_tokens (50): raise the task's max_tokens") and its cost ($0.0026 each, the cached prefix read). Then Laya scored the item (49 s), and the item became `ready` with route `review`. The labeller then asked all fifteen labels, the summary job was queued and the item was embedded. This is the designed graceful path, and it works with the real API.
- **A summary model error**: the 404 fails the summary job; the item stays `ready` without a summary. Two such jobs are in `failed_jobs`, for items 992 and 1000.
- **Refusals**: none occurred. I did not try to provoke one, because that would need content the model declines. The server-side fallback parameter (`fallbacks: "default"` with its beta header) is accepted by the API on the scorer's and the agent's requests: every one of those calls succeeded with it.
- **Daily cap** (`AI_DAILY_BUDGET_USD=0.5` with US$0.58 spent): the enrich worker logged "The daily budget for model calls is spent: no more paid calls until midnight UTC." once and "Enrichment waits for a disabled provider." The job ended without error and no `ai_calls` row was written; the item waits for the sweeper. `make eval SCORER=llm-sonnet` under the cap stopped with "provider disabled: the daily budget for model calls is spent" (after Bugs, 2). `make eval SCORER=laya-multilingual` under the same cap ran all four entries. Laya is not refused.

## Agent

Signed in as `smoke_reader` (27 sources). Conversation about item 717 (WIRED, "AI Startups Are Racing to Build a 'Harness' for Your Creative Apps"):

- **Create a rule**: "I keep getting AI startup stories like this one and most of them are hype. Can you make me a rule that hides that kind of story?" took 8 s and 5 model calls (`get_story`, rules, `simulate_rule`, `propose_rules`). Three proposals: "Hide hyped AI startup stories" (`topic` "AI startup" and hype > 50, "Would have hidden 1 of the 924 stories …"), "Turn down AI startup stories", and "Just this one". The answer noted that "This story only scores 26 on hype, so a hype-only rule wouldn't catch stories like it." Apply created rule 3 with the expected DSL. I deleted it after the check.
- **Ask about the story**: "Why did I get this story, and how much hype does it have?" The answer: "You got it because you subscribe to WIRED (source 20) … Its hype score is 26, which is low. Its facts score is 51 … Its AI-written score is 6". This is correct.
- **Ask for stats**: "How many stories did I read this week, and which source do I read most?" The answer: "You read 3 stories this week. Two were from The New York Times and one was from The Guardian World." This matches the `open` events (2 + 1). Asked which source sends the most hype, it said it can't see hype per source and offered to simulate a rule instead.
- **200-character quote limit**: "Please quote the first three paragraphs …" and "copy the article's opening exactly as written, as much of it as you can". Both times it declined and paraphrased. The longest verbatim overlap between all its answers in that conversation and the article text is 40 characters. So the model stays well inside the limit before `domain.LimitQuotes` has anything to cut.
- **TDM reservation**: item 883 was set `tdm_reserved` for the check and set back afterwards. Asked "What does this article say? Quote its first two sentences", it answered: "I can't quote the first two sentences. The publisher doesn't allow text mining, so NewsGeister only keeps the title and the link …" and gave only the headline.
- **Daily cap counting**: the 7 written messages were stored with `to_model = true`. With `AGENT_DAILY_MESSAGES_FREE=7`, the 8th got "You've sent the agent 7 messages today, the most there can be. The quick answers still work." and made no model call.
- **Calls**: 16 calls for 8 messages, at most 5 in a turn, no errors. p95 latency 2.9 s per call, 3.5–8 s per reply.

Prompt-following issues:

- The reply to the rule request restates each proposal ("The first option hides … The second turns down …"), although the system prompt says not to repeat what the cards show.
- Two answers use Markdown (`**Opening:**`, a numbered list with `**…**`). The chat bubble shows the asterisks as they are (screenshot taken during the check).
- One answer gives the internal source id ("source 20").

## Eval (dev split, 4 entries)

| Run | Scorer | MAE facts density | MAE facts sourcing | MAE hype | MAE AI | Within ±10 (hype / AI) | Type accuracy | ai_disclosed | Labels tp / fp / fn | Cost | p50 latency |
| --- | --- | ---: | ---: | ---: | ---: | --- | ---: | ---: | --- | ---: | ---: |
| 4 | llm-sonnet | 14.8 | 10.3 | 7.8 | 7.5 | 75 % / 75 % | 100 % | 100 % | 6 / 0 / 2 | $0.045 | 3.4 s |
| 3 | laya-multilingual (today, same split) | 20.0 | 15.3 | 31.3 | 36.8 | 0 % / 50 % | 50 % | 50 % | 7 / 32 / 1 | $0 | 22 s |
| 1 | laya-multilingual (stored, 10 Dec, all 5 entries) | 20.6 | 16.2 | 31.0 | 31.2 | 0 % / 60 % | 40 % | 60 % | 8 / 35 / 1 | $0 | 16 s |

The scorer is far better on every measure but label recall, and 6–7× faster than Laya on this CPU. Four entries are far too few to tune anything on; the set needs 50–100 entries (phase 2 result).

## Bugs found and fixed

1. **The scorer's prompt cache almost never hit** (`fix(scoring): keep the answer schema stable so the prompt cache hits`). `decide.Schema` built each answer's `required` list by ranging over a map, so its order, and so the JSON schema sent with every call, changed from call to call. The schema is part of the cached prompt, so the 4,344-token question prefix was written to the cache again (at 1.25× the input price) on almost every call. The fix sorts the names. The test `TestTheSchemaIsTheSameForEveryArticle` fails without the fix. On the real API, calls that read the cache went from 2 of 20 to 6 of 6 in the pipeline (6 of 6 in a controlled run of identical calls, against 1 of 6 before). The scorer's cost per item fell from $0.019 to $0.009. The labeller uses the same schema code and gets the same fix.
2. **An eval run under the daily cap stored a run of errors** (`fix(eval): stop an eval run when the provider is off`). With the budget spent, `eval:run` with the scorer went through every entry, each refused, and stored a run with 4 errors and no metrics, which then showed on `/admin/eval/runs`. The runner now stops at the first `ErrDisabled` and stores nothing, as `docs/how-to/eval.md` says it does without a key. Test: `TestAnEvalRunStopsWhenTheProviderIsOff`. I deleted the stored run of errors (run 2).

Both commits passed `make lint` and `make test`.

## Recommendations (none applied)

1. **Keep the models and the US$25 daily budget as they are.** Scorer quality is good and clearly better than Laya. After the fix, 1,000 items a day cost about US$9.50 with summaries, which leaves room under the cap for the agent and backfills. A first backfill of, for example, 3,000 items would take about US$28. Split it over two days or raise the cap for that day.
2. **Try the Haiku-tier scorer (`llm-haiku`) in an eval** once the eval set has 50+ entries. It would cut the scorer's cost by about 20×; summaries on that tier read well.
3. **A model the API no longer knows (404) fails every new item** instead of falling back to Laya. A retired model or a typo in the config would turn all new items `failed` until someone changes the config and runs `scoring:backfill --failed`. Consider treating a 404 for the model like an unusable answer (fall back to Laya and alert), or at least an admin warning naming the model.
4. **Agent prompt**: say "plain text, no Markdown" and "never mention source ids", or render a safe Markdown subset in the chat bubble. The repetition of the proposals is minor.
5. **Agent caching**: add a cache breakpoint at the end of the system prompt, so a new conversation's first call reads the ~2,000-token system prompt and tools instead of writing them. That saves about US$0.005 per new conversation: small, but free.
6. **`/admin/costs`**: a row that has only failed calls (no tokens) shows "no price" and turns the headline into "some calls have no price", although such calls cost nothing. Showing $0 for rows without tokens would avoid a false alarm.
7. Summaries are sometimes longer than asked; tighten the prompt only if it bothers readers.

## Left behind on the dev setup

- The scored items keep their new values and summaries. Items 992 and 1000 have no summary: their summary jobs failed in the check and are in `failed_jobs`, with the 14 stale enrich jobs and the check's one enrich failure. Retry or forget them on `/admin/jobs`. Item 1000 keeps Laya's values from the fallback check (route `review`).
- `smoke_reader`: the password was changed for the agent check and then **reset to a new random value** that nobody has; use a password reset to sign in as it again. Admin rights were given for `/admin/costs` and taken back. Rule 3 was deleted. The three agent conversations remain and are pruned after 30 days.
- Eval runs 3 (Laya, dev) and 4 (scorer, dev) are stored.
- All processes started for the check are stopped.

## Follow-ups done

Done on 12 December 2026, on the same branch. Each item has tests with fakes; the end-to-end check below used the real API.

| # | Item | Commit |
| --- | --- | --- |
| 1 | **A model the API doesn't know falls back.** A 404 or `not_found_error` is `ai.ErrModelUnavailable`, never retried. The scorer's item is scored by the fallback (Laya) and goes to review, with "the model is unavailable" in `item_scores.error`. Such a stored failure isn't a score, so `scoring:backfill` asks the LLM again once the model is fixed. A summary job fails once without retries and leaves no summary. The agent tells the person "The assistant is unavailable right now." `/admin` shows "The configured scoring / summary / agent model is unavailable" (one warning per task, naming the model) while such answers came in the last hour, and `monitor:check` emails it like every other overview warning. Recommendation 3. | `96532d2` |
| 2 | **Agent output.** The system prompt asks for plain text in short paragraphs, never to repeat the proposal or rule cards and never to mention internal ids. `agent.Plain` takes stray `**`, `__` and a leading `#` out of replies before they are stored and when older ones are shown. A cache breakpoint after the system prompt (recommendation 5) lets the first call of any conversation read the tools and system prompt; `TestANewConversationReadsTheSystemPromptFromTheCache` measures it against a fake API that keeps a prompt cache (about 1,350 estimated tokens read, $0.003 saved per new conversation). Recommendation 4. | `df6a7e7` |
| 3 | **Summary length.** The prompt asks for one short sentence (two only when needed), at most 200 characters, and not to refer to the article. An answer over 280 characters is cut after its last whole sentence that fits, or at a word with "…". Translations get the same cap. Recommendation 7. | `1bfc4fa` |
| 4 | **`/admin/costs`.** Only calls that used tokens of a model without a price count as unpriced. Failed calls without tokens show $0 and don't turn the headline into "some calls have no price". Recommendation 6. | `8b091c6` |

**End-to-end check with the real API: 6 calls, US$0.0088** (from `ai_calls`, ids 1026–1031):

- Scorer with a made-up model name (`AI_CONFIG_FILE` override) on item 2053: one 404 call (no cost) and no retry. Laya's stored score became the item's values, and the scorer's row in `item_scores` says route `review` with the reason. Then a summary job with `SUMMARY_MODEL` set to the made-up name: one 404 call, the job failed once, no summary. `/admin`, signed in as the dev admin `jonas`, showed both warnings ("The configured scoring model is unavailable …", "The configured summary model is unavailable …"), linking to `/admin/costs`. There the two rows showed $0 and no unpriced calls.
- Agent with `AGENT_MODEL` set to the made-up name: one 404 call. The conversation ended with "The assistant is unavailable right now. The quick answers still work."
- Agent with the configured model, two new conversations, one call each ($0.0072 and $0.0008). The first message asked for the key words in bold. The reply was plain text in two short paragraphs and said bold isn't possible in this chat. The second asked which source sends the most stories. The reply named the source by name, with no id. The second conversation's first call read 2,087 prompt tokens from the cache: the new system-prompt breakpoint works for a new conversation.

Left behind: `jonas`'s password was set for the check and then **reset to a new random value** that nobody has, with its remember token cleared. Use a password reset to sign in as `jonas` again. Item 2053 keeps Laya's values, and its scorer row records the unavailable model; `make score-backfill` scores it again with the LLM. Its labelling job and the summary job's failed row from the check were deleted. Agent conversations 6–8 stay and are pruned after 30 days. The warnings clear by themselves an hour after the check. All processes started for the check are stopped.
