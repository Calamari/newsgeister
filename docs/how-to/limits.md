# Limits: what can make us send mail or call a model

Every route, command and job that can make NewsGeister send an email or call a language or embedding model, with its limits and the test that hits each one. A new one needs a line here and a test.

Some rules hold for every limit:

- **Per person, per IP or both.** A route throttle (`routes/web.go`) counts per signed-in person, or per IP address for guests.
- **Per recipient address.** These limits count under a keyed hash of the address (`limits.Recipient`, HMAC with `EMAIL_HMAC_KEY`), never the address itself.
- **Nothing gives away which addresses have accounts.** A request over a per-address limit gets the same answer as one under it; the mail just isn't sent.
- **Limits live in code, not in config.** The mail limits are in `limits/limits.go`, the social ones in `services.Social`, and the agent and label caps in `services.Agent` and `services.Labels`.

## The global cap on model spend

Every model call goes through `ai.Gateway.Do`: the scorer, the labeller, summaries, translations, embeddings and the agent, for any provider. `grep -rn "Gateway.Do\|Client.Send\|Client.Embed\|Messages(ctx" --include=*.go internal` shows there is no other path: the provider clients are called only inside it.

- **The cap.** The gateway refuses calls **to paid models** once the paid calls of the current UTC day cost `AI_DAILY_BUDGET_USD`. The default is **$25**; `0` turns the cap off.
  - **Only money is capped.** A model is paid when it has a price above zero in the AI config's price table, or, missing from the table, when its provider has one there (a new Anthropic model without a price is still paid for): `ai.Config.Paid`. Laya, the fake provider and local scoring have no price; they cost nothing, don't count, and are **never refused**, so scoring, embeddings and labels from Laya go on when the Anthropic budget is spent.
  - The gateway reads the day's spend from `ai_calls` once a minute and adds its own calls in between. Several processes can therefore overrun the cap by what they spend in that minute.
  - One call at a time reads the spend, with a 2-second timeout, without holding the gateway's lock; the others go on with what is known.
  - **A failed read** falls back to what is known: a day already known to be over the cap keeps refusing; a day whose spend was never read lets calls through, with a warning in the log. A failed read is tried again after 10 seconds.
- **What happens over the cap.** A refused call fails with `ai.ErrOverBudget`, which is also `ai.ErrDisabled`, so everything treats it as a provider that is off:
  - enrichment leaves the item for the sweeper;
  - summaries and labels wait;
  - the agent shows its notice.

  The log has one warning per process and day.
- **Where to see it.** `/admin/costs` shows the day's spend.
- **Tests:** `internal/ai/budget_test.go` (`TestTheDailyBudgetStopsEveryModelCall`, `TestTheDailyBudgetLeavesFreeModelsAlone`, `TestAFailedSpendReadKeepsAKnownOverspend`, `TestASlowSpendReadDoesNotStallOtherCalls`).

## Mail

| What sends it | Trigger | Limits | Test |
|---|---|---|---|
| Verification email | `POST /register` | 5 a minute and **20 a day** per IP | `TestSignUpsAreLimitedPerIPADay` |
| Verification email again | `POST /email/verification-notification` | 6 a minute and **10 a day** per person | `TestVerificationLinksAreLimitedPerPersonADay` |
| "Someone tried to use your address" | sign-up or email change to a taken address | **1 an hour and 3 a day per address** | `TestTheAddressInUseNoteIsLimitedPerAddress` |
| Password reset link | `POST /forgot-password` | 5 a minute and **30 a day** per IP; **3 an hour and 5 a day per address**, counted for every address; the framework adds one a minute per account | `TestPasswordLinkRequestsAreLimitedPerIPADay`, `TestPasswordLinksAreLimitedPerAddressWhetherOrNotItHasAnAccount` |
| Link to confirm a new address | `POST /settings/email` | 5 a minute and **10 a day** per person; **3 an hour and 5 a day per address** | `TestEmailChangesAreLimitedPerPersonAndPerAddress` |
| Invite or recommendation by email | `POST /recommendations` with addresses, the invite dialog | `EMAIL_INVITES_PER_DAY` (10) per sender in any 24 hours; one email per sender and address, ever; 3 per address in 30 days from anyone; never to an opted-out address; 10 recommendations a minute and `RECOMMENDATIONS_PER_DAY` (50) per person | `TestASenderSendsAtMostTenInviteEmailsADay`, `TestEmailInvitesAreLimitedOverAnyTwentyFourHours`, `TestInvitesPerAddressAreLimited`, `TestInAppDeliveriesByEmailFollowThePerAddressLimits`, `TestRecommendationsAreLimitedPerDay`, `TestTheEmailLimitHoldsUnderConcurrentRequests` |
| Report confirmation (Art. 16 (4) DSA) | `POST /reports` | 10 a minute and 5 a minute, 50 a day per person or IP; **3 a day per address** | `TestReportsAreRateLimited`, `TestOneAddressGetsAFewConfirmationsADay` |
| Decision on a report, statement of reasons, outcome of an objection | an admin's decision (`PATCH /admin/reports/…`) | one per decision and party; admins only | `TestADecisionTellsTheReportersAndTheAuthor`, `TestEachDecisionTakesOneObjection` |
| Objection | `POST /reports/{report}/objection/{party}` (signed link) | 5 a minute per IP; **one per decision** | `TestEachDecisionTakesOneObjection` |
| "Download my data" link | `POST /settings/exports` → job `privacy.export` | 5 a minute; **one export per person in 24 hours** | `TestTheExportLinkIsThePersonsAndExpires` |
| Link to confirm a deletion (no password) | `POST /settings/deletion` | 5 a minute; **3 a day per person**, to their own address | `TestDeletionLinksAreLimitedPerPersonADay` |
| "Your account was deleted" | job `privacy.delete-account` | one per deletion | `TestDeletingAnAccountLeavesNothingOfThePerson` |
| Morning digest | scheduler `digest:run` (every 5 minutes) | **one per person and day**, only when turned on | `TestTheDigestGoesOutOnceWhateverRunsTwice`, `TestDigestRunSendsOnceAtTheGivenTime` |
| Digest preview | `digest:preview` (command), `/dev/mail/digest` | local and testing only, to Mailpit or the log | `TestTheDigestPreviewGoesToMailpitLocally`, `TestPreviewsGoToTheLogUnlessTheMailStaysOnThisMachine` |
| Receipt | billing webhook / sync (`billing.*` jobs) | one per payment; webhook 600 a minute per IP | `TestReceiptsCarryTheVATAndAreNumberedWithoutGaps` |
| Retried mail job | `POST /admin/jobs/…/retries` | admins only, 30 a minute | `TestRetryAllRetriesEachFailedJobOnce` |

Mail goes out through the `mail` queue: `laravel.mail.deliver` jobs, 3 tries. Locally it goes to Mailpit.

## Model calls

| What calls a model | Trigger | Limits | Test |
|---|---|---|---|
| Agent (Anthropic) | `POST /agent/messages` → job `agent:work` | 20 requests a minute (route) and **10 messages a minute** per person; **`AGENT_DAILY_MESSAGES_FREE` (20) / `AGENT_DAILY_MESSAGES_PAID` (100) messages to the model a day**; quick answers don't count; per turn at most 6 model calls and 60,000 tokens (`max_calls`, `max_turn_tokens` in the AI config); the global cap | `TestAgentMessagesAreLimitedPerMinute`, `TestAgentMessagesHaveADailyCap`, `TestQuickAnswersDontCountTowardTheDailyCap`, `TestPaidPeopleGetTheHigherAgentCapFromTheNextMessage` |
| Labeller backfill for a new label | `POST /agent/applications` (applying a rule) → job `labels.backfill` | 30 a minute; **`LABELS_PER_DAY` (3) new labels per person a day**; **`LABELS_MAX_ACTIVE` (60) active labels in all**; stories of the last `BackfillWindow` only; the global cap | `TestNewLabelsAreLimitedPerPersonAndDay`, `TestActiveLabelsHaveAGlobalCap` |
| Scorer, embedding, summary, labeller, shadow scorer | the fetcher's new items → jobs `items.enrich`, `items.summarize`, `items.label`, `items.shadow` | one enrichment per item (item lock); one summary per item and language; never for a TDM-reserved item (ADR 0009); the global cap | `TestReservedArticlesKeepTheirTitleLinkAndExcerptOnly`, `TestItemsWaitingForEnrichmentAreSweptOnlyAfterHours` |
| Translation of a summary | reading the stream in another summary language → job `items.translate` | one per item and language; the global cap | `TestSummariesFallBackToTheArticlesLanguageWhileTranslated` |
| Rescoring, eval runs | `scoring:backfill`, `eval:run` (commands), `/admin/eval` | admins and operators only; the global cap | `TestAnEvalRunScoresTheEntriesAndShowsItsMetrics` |
| Running a failed item again | `scoring:backfill --item` (command), "Run again" (`POST /admin/items/{item}/runs`), Retry of a failed `items.enrich` job (`/admin/jobs`) | admins and operators only; 30 a minute per admin; one item per press, and only a failed one; the item lock and the global cap | `TestRunningItemsAgainIsThrottled`, `TestAnAdminRunsAFailedItemAgain` |

## Not mail, not models, but outbound

- **Source discovery** (`POST /sources/discoveries`): 5 a minute and 30 an hour per person (`TestAddingSourcesIsRateLimited`).
- **Feed and article fetches** follow the politeness rules in `docs/how-to/ingest.md`: one request per host at a time, a 2 s gap, robots.txt and TDMRep.
- **Picture fetches** share those rules and host turns, at most one per item, 10 MB each, tried at most three times. Serving them (`/img/…`) is limited to 1,200 a minute per address.
