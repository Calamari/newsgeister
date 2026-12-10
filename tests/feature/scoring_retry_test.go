package feature_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pgvector/pgvector-go"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/internal/ai"
	"app/internal/ai/decide"
	"app/internal/ai/enrich"
	"app/internal/domain"
	"app/jobs"
	"app/services"
	"app/tests"
)

const harbourStory = `The harbour authority opened a new ferry line to the islands on Monday. Boats leave every hour
from the north pier, and the fare is the same as the bus. The authority expects four thousand passengers a day in summer.`

// storyItem adds an item of the source with text, in state, published at,
// as ingest would leave it after dedup.
func storyItem(t *testing.T, ctx context.Context, sourceID int64, title, text string, state domain.ItemState, at time.Time) int64 {
	t.Helper()
	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `
		insert into items (source_id, url, canonical_url, title, language, state, published_at, created_at, updated_at)
		values ($1, $2, $2, $3, 'en', $4, $5, $5, $5) returning id`,
		sourceID, fmt.Sprintf("https://example.org/%d/%d", sourceID, time.Now().UnixNano()), title, string(state), at,
	).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.From(ctx).ExecContext(ctx, `
		update items set cluster_id = id where id = $1;`, id)
	if err == nil {
		_, err = db.From(ctx).ExecContext(ctx, `
			insert into item_contents (item_id, text, html, extracted_at, extractor_version) values ($1, $2, '', now(), 'test')`,
			id, text)
	}
	if err != nil {
		t.Fatal(err)
	}

	return id
}

// embed stores the fake embedding of the item's text, as the pipeline would.
func embed(t *testing.T, ctx context.Context, id int64, title, text string) {
	t.Helper()
	vector, err := ai.FakeEmbedder{}.Embed(ctx, enrich.State(title, text))
	if err == nil {
		_, err = db.From(ctx).ExecContext(ctx, `
			insert into item_enrichments (item_id, embedding, embedding_model, created_at) values ($1, $2, 'fake', now())
			on conflict (item_id) do update set embedding = excluded.embedding, embedding_model = 'fake'`,
			id, pgvector.NewVector(vector))
	}
	if err != nil {
		t.Fatal(err)
	}
}

func source(t *testing.T, client *laraveltest.Client, name string) int64 {
	t.Helper()

	return addSource(t, client, "https://"+name+".example.org/feed.xml")
}

func count(t *testing.T, ctx context.Context, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.From(ctx).QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func TestNeighboursAreItemsOfOtherSourcesInTheWindow(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	a, b, c := source(t, client, "a"), source(t, client, "b"), source(t, client, "c")
	now := time.Now().UTC()

	target := storyItem(t, ctx, a, "Ferry line", harbourStory, domain.StateEnriched, now)
	match := storyItem(t, ctx, b, "Ferry line", harbourStory, domain.StateReady, now.Add(-time.Hour))
	sameSource := storyItem(t, ctx, a, "Ferry line", harbourStory, domain.StateReady, now.Add(-time.Hour))
	tooOld := storyItem(t, ctx, b, "Ferry line", harbourStory, domain.StateReady, now.Add(-72*time.Hour))
	failed := storyItem(t, ctx, c, "Ferry line", harbourStory, domain.StateFailed, now)
	other := storyItem(t, ctx, c, "Budget", "The council passed next year's budget after a long debate about schools.", domain.StateReady, now)
	for _, id := range []int64{target, match, sameSource, tooOld, failed, other} {
		embed(t, ctx, id, "Ferry line", harbourStory)
	}
	embed(t, ctx, other, "Budget", "The council passed next year's budget after a long debate about schools.")

	neighbours, err := services.From(ctx).Store.Neighbours(ctx, target, a, now.Add(-48*time.Hour), now.Add(48*time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(neighbours) != 2 || neighbours[0].ItemID != match || neighbours[0].Similarity < 0.999 || neighbours[1].ItemID != other {
		t.Fatalf("neighbours = %+v, want %d (identical) then %d", neighbours, match, other)
	}

	joined := storyItem(t, ctx, a, "Ferry line", harbourStory, domain.StateReady, now)
	if _, err := db.From(ctx).ExecContext(ctx, "update items set cluster_id = $1 where id = $2", target, joined); err != nil {
		t.Fatal(err)
	}
	if err := services.From(ctx).Store.JoinCluster(ctx, target, neighbours[0].ClusterID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, ctx, "select count(*) from items where cluster_id = $1 and id in ($2, $3, $4)", match, target, joined, match); n != 3 {
		t.Errorf("%d of the target, the item in its cluster and the match share the cluster, want 3", n)
	}
}

func TestARetryClustersAnItemWhoseEmbeddingWasStored(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	a, b := source(t, client, "a"), source(t, client, "b")
	now := time.Now().UTC()
	match := storyItem(t, ctx, b, "Ferry line", harbourStory, domain.StateReady, now.Add(-time.Hour))
	embed(t, ctx, match, "Ferry line", harbourStory)

	// The job stopped after the signals and the embedding were stored.
	id := storyItem(t, ctx, a, "Ferry line", harbourStory, domain.StateExtracted, now)
	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()
	if _, err := db.From(ctx).ExecContext(ctx, "update items set state = 'enriched', cluster_id = id where id = $1", id); err != nil {
		t.Fatal(err)
	}
	embeddings := count(t, ctx, "select count(*) from ai_calls where task = 'embedding'")

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready", "cluster_id": match})
	if n := count(t, ctx, "select count(*) from ai_calls where task = 'embedding'"); n != embeddings {
		t.Errorf("the retry embedded the item again (%d calls, was %d)", n, embeddings)
	}
}

func TestARetryAfterTheScoreWasStoredMakesItTheSignals(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())
	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	// The job stopped between storing the score and making it the signals.
	_, err := db.From(ctx).ExecContext(ctx, `
		update items set state = 'extracted' where id = $1;`, id)
	if err == nil {
		_, err = db.From(ctx).ExecContext(ctx, `
			update item_enrichments set scorer = null, model = null, rubric_version = null, facts_density = null,
				facts_sourcing = null, hype = null, ai_likelihood = null, type = null where item_id = $1`, id)
	}
	if err != nil {
		t.Fatal(err)
	}
	signals := count(t, ctx, "select count(*) from ai_calls where task = 'signals'")

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready"})
	if n := count(t, ctx, `select count(*) from item_enrichments e join item_scores s on s.item_id = e.item_id
		where e.item_id = $1 and e.scorer = 'laya-multilingual' and e.facts_density = s.facts_density and e.type = s.type`, id); n != 1 {
		t.Error("the item's signals aren't the stored score's")
	}
	if n := count(t, ctx, "select count(*) from ai_calls where task = 'signals'"); n != signals {
		t.Errorf("the retry asked the scorer again (%d calls, was %d)", n, signals)
	}
}

func TestItemsWaitWhileTheirScorerIsDisabled(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"SIGNALS_SCORER": "llm-sonnet"}))
	ctx := client.Context()
	if name := services.From(ctx).Enricher.Scorer.Name(); name != "llm-sonnet" {
		t.Fatalf("active scorer = %s, want the configured llm-sonnet, disabled", name)
	}
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "extracted"})
	client.AssertDatabaseCount("item_scores", 0)
}

func TestFailedEnrichmentsCanBeQueuedAgain(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())
	if err := (jobs.EnrichItem{ItemID: id}).Failed(ctx, errors.New("laya: HTTP 503")); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "failed", "failed_step": "enrichment"})

	client.Command("scoring:backfill --failed").AssertSuccessful().AssertErrorOutputContains("Queued 1 failed items")

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready", "failed_step": nil, "error": nil})
}

func TestAFailingShadowScorerDoesNotFailTheItem(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	ctx := client.Context()
	pipeline := services.From(ctx).Enricher
	pipeline.Shadow = decide.Fake{Scorer: "llm-sonnet", Err: &ai.StatusError{Provider: "anthropic", StatusCode: 400, Message: "bad request"}}
	pipeline.ShadowShare = 1
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()
	client.AssertDatabaseHas("jobs", map[string]any{"queue": "shadow"})
	client.Command("queue:work --queue=shadow --stop-when-empty").AssertSuccessful()

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready"})
	client.AssertDatabaseCount("failed_jobs", 1)
	client.AssertDatabaseMissing("item_scores", map[string]any{"scorer": "llm-sonnet"})
}

func TestARefusedScoreFallsBackToLaya(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	s := services.From(ctx)
	refusal := fmt.Errorf("%w: %w", decide.ErrUnusable, ai.ErrRefused)
	s.Enricher.Scorer = decide.Fake{Scorer: "llm-sonnet", Err: refusal, Gateway: s.AI.Gateway, Task: ai.TaskSignals}
	s.Enricher.Fallback = decide.Fake{Scorer: "laya-multilingual"}
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready"})
	client.AssertDatabaseHas("item_scores", map[string]any{"item_id": id, "scorer": "llm-sonnet", "route": "review", "facts_density": nil})
	client.AssertDatabaseHas("item_enrichments", map[string]any{"item_id": id, "scorer": "laya-multilingual"})
	if n := count(t, ctx, "select count(*) from ai_calls where task = 'signals' and error like '%declined%'"); n != 1 {
		t.Errorf("%d refused calls logged, want 1", n)
	}
}

func TestARefusedScoreWithoutFallbackGoesToReviewWithoutSignals(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	pipeline := services.From(ctx).Enricher
	pipeline.Scorer = decide.Fake{Scorer: "llm-sonnet", Err: fmt.Errorf("%w: %w", decide.ErrUnusable, ai.ErrRefused)}
	pipeline.Fallback = nil
	id := storyItem(t, ctx, source(t, client, "a"), "Ferry line", harbourStory, domain.StateExtracted, time.Now().UTC())

	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()
	client.Attempt(jobs.EnrichItem{ItemID: id}).AssertSucceeded()

	client.AssertDatabaseHas("items", map[string]any{"id": id, "state": "ready"})
	client.AssertDatabaseHas("item_enrichments", map[string]any{"item_id": id, "scorer": "llm-sonnet", "facts_density": nil})
	client.AssertDatabaseHas("item_scores", map[string]any{"item_id": id, "scorer": "llm-sonnet", "route": "review"})
	var failure string
	if err := db.From(ctx).QueryRowContext(ctx, "select error from item_scores where item_id = $1", id).Scan(&failure); err != nil || !strings.Contains(failure, "declined") {
		t.Errorf("stored error = %q, %v; want the refusal", failure, err)
	}
}
