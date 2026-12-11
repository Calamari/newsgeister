package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_10_000000_enable_vector_extension", Run: enableVectorExtension},
	{Name: "2026_12_10_000001_create_sources_table", Run: createSourcesTable},
	{Name: "2026_12_10_000002_create_items_table", Run: createItemsTable},
	{Name: "2026_12_10_000003_create_item_contents_table", Run: createItemContentsTable},
	{Name: "2026_12_10_000004_create_item_enrichments_table", Run: createItemEnrichmentsTable},
	{Name: "2026_12_10_000005_create_item_summaries_table", Run: createItemSummariesTable},
	{Name: "2026_12_10_000006_create_ai_calls_table", Run: createAICallsTable},
	{Name: "2026_12_11_000000_add_ingest_columns", Run: addIngestColumns},
	{Name: "2026_12_12_000000_create_host_turns_table", Run: createHostTurnsTable},
	{Name: "2026_12_12_000001_add_simhash_bands_to_items", Run: addSimhashBandsToItems},
	{Name: "2026_12_13_000000_add_scoring_columns", Run: addScoringColumns},
	{Name: "2026_12_13_000001_create_labels_table", Run: createLabelsTable},
	{Name: "2026_12_13_000002_create_item_scores_table", Run: createItemScoresTable},
	{Name: "2026_12_13_000003_create_eval_tables", Run: createEvalTables},
	{Name: "2026_12_14_000000_add_scoring_retry_columns", Run: addScoringRetryColumns},
	{Name: "2026_12_15_000000_add_accounts", Run: addAccounts},
	{Name: "2026_12_15_000001_create_subscriptions_table", Run: createSubscriptionsTable},
	{Name: "2026_12_15_000002_create_reading_tables", Run: createReadingTables},
	{Name: "2026_12_15_000003_add_ranking_columns", Run: addRankingColumns},
	{Name: "2026_12_16_000000_add_pending_email", Run: addPendingEmail},
	{Name: "2026_12_16_000001_add_llm_scored", Run: addLLMScored},
	{Name: "2026_12_17_000000_create_agent_tables", Run: createAgentTables},
	{Name: "2026_12_18_000000_add_agent_review_fixes", Run: addAgentReviewFixes},
	{Name: "2026_12_18_000001_add_stream_match_columns", Run: addStreamMatchColumns},
	{Name: "2026_12_19_000000_create_social_tables", Run: createSocialTables},
}
