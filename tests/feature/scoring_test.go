package feature_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/services"
	"app/tests"
)

func TestReadyItemsAreScoredEmbeddedAndSummarized(t *testing.T) {
	client := tests.New(t)
	site := newsSite(t)
	sourceID := addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()

	client.AssertDatabaseCount("item_scores", 2)
	client.AssertDatabaseHas("item_scores", db.Values{"scorer": "laya-multilingual", "rubric_version": "v1"})
	client.AssertDatabaseHas("item_enrichments", db.Values{"scorer": "laya-multilingual", "embedding_model": "fake"})
	client.AssertDatabaseCount("item_summaries", 2)
	for _, task := range []string{"signals", "embedding"} {
		client.AssertDatabaseHas("ai_calls", db.Values{"task": task, "error": nil})
	}

	ctx := client.Context()
	var scores, languages, unscored, withoutVector int
	var averages *string
	err := db.From(ctx).QueryRowContext(ctx, `select
			(select count(*) from item_scores where scorer = 'laya-multilingual'),
			(select count(*) from items where state = 'ready' and language = 'en'),
			(select count(*) from items i join item_enrichments e on e.item_id = i.id
				where e.facts_density is null or e.type is null),
			(select count(*) from item_enrichments where embedding is null),
			(select avg_signals::text from sources where id = $1)`, sourceID).
		Scan(&scores, &languages, &unscored, &withoutVector, &averages)
	if err != nil {
		t.Fatal(err)
	}
	if scores != 2 || languages != 2 || unscored != 0 || withoutVector != 0 || averages == nil {
		t.Errorf("%d scores, %d ready in English, %d unscored, %d without a vector, averages %v",
			scores, languages, unscored, withoutVector, averages)
	}
}

func TestTheFeedStandsInForAnArticleThatCantBeRead(t *testing.T) {
	client := tests.New(t)
	long := strings.Repeat("The harbour authority opened a new ferry line to the islands this week. ", 10)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel>
<title>Harbour News</title><link>%[1]s</link><language>en</language>
<item><title>Gone</title><link>%[1]s/gone</link><pubDate>%[2]s</pubDate><content:encoded><![CDATA[<p>%[3]s</p>]]></content:encoded></item>
<item><title>Video</title><link>%[1]s/video</link><pubDate>%[2]s</pubDate><description>Watch the video.</description></item>
<item><title>Lost</title><link>%[1]s/lost</link><pubDate>%[2]s</pubDate><description>Read more.</description></item>
</channel></rss>`, "http://"+r.Host, time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z), long)
		case "/video":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><html><head><title>Video</title></head><body><nav>Home</nav><video src="v.mp4"></video></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()

	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/gone", "state": "ready", "content_origin": "feed"})
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/video", "state": "skipped"})
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/lost", "state": "failed"})
}

func TestTheBackfillQueuesItemsWithoutScores(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,enrich,summaries --stop-when-empty").AssertSuccessful()

	ctx := client.Context()
	if _, err := db.Exec(ctx, "delete from item_scores"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "delete from item_enrichments"); err != nil {
		t.Fatal(err)
	}

	client.Command("scoring:backfill --since=7d").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 2)
	client.Command("queue:work --queue=enrich --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("item_enrichments", 2)

	client.Command("scoring:backfill --since=7d").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 0)

	client.Command("scoring:backfill --scorer=no-such-scorer").AssertFailed()
}

func TestWithAnAnthropicKeyTheLLMScoresAndLayaShadows(t *testing.T) {
	client := tests.New(t, adminCredentials, laraveltest.Env(map[string]string{
		"ANTHROPIC_API_KEY": "test-key", "SIGNALS_SHADOW_SHARE": "1",
	}))
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()

	client.AssertDatabaseCount("item_scores", 4)
	client.AssertDatabaseHas("item_scores", db.Values{"scorer": "laya-multilingual"})
	client.AssertDatabaseMissing("item_enrichments", db.Values{"scorer": "laya-multilingual"})
	client.AssertDatabaseHas("item_enrichments", db.Values{"scorer": "llm-sonnet"})
	admin := client.WithHeader("Authorization", basicAuth("admin", "secret"))
	admin.Get("/admin/eval?list=disagreement").AssertOK().
		AssertProp("activeScorer", "llm-sonnet").
		AssertProp("shadowScorer", "laya-multilingual").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("candidates", 2).Etc()
		})
}

func TestStoredDisagreementsStayListedWithoutAShadowScorer(t *testing.T) {
	client := tests.New(t, adminCredentials, laraveltest.Env(map[string]string{
		"ANTHROPIC_API_KEY": "test-key", "SIGNALS_SHADOW_SHARE": "1",
	}))
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	services.From(client.Context()).Enricher.Shadow = nil

	client.WithHeader("Authorization", basicAuth("admin", "secret")).Get("/admin/eval?list=disagreement").AssertOK().
		AssertProp("shadowScorer", "").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("candidates", 2).Etc()
		})
}
