package feature_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/ingest/expand"
	"app/internal/store"
	"app/services"
	"app/tests"
)

// digestSite serves a newsletter: a feed whose entries link to issue pages,
// and an issue that links to two articles of the same host and a sponsor.
func digestSite(t *testing.T, entryContent string) *httptest.Server {
	t.Helper()

	issue := `<!doctype html><html><head><title>Digest 2026-12-11</title></head><body>
<section><article><a href="https://sponsor.example/buy"><h3>Buy our product (Sponsor)</h3></a></article></section>
<section><header><h3>Transport</h3></header>
<article><a href="/articles/one?utm_source=digest"><h3>Night buses are coming (3 minute read)</h3></a><div class="newsletter-html">Six lines from April.</div></article>
<article><a href="/articles/two"><h3>Spring arrives earlier (2 minute read)</h3></a><div class="newsletter-html">Records of three hundred stations.</div></article>
</section></body></html>`
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
		case "/feed.xml":
			published := time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z)
			w.Header().Set("Content-Type", "application/rss+xml")
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel>
<title>Digest</title><link>%[1]s</link><language>en</language>
<item><title>Buses 🚌, spring 🌱</title><link>%[1]s/tech/2026-12-11</link><guid>%[1]s/tech/2026-12-11</guid><pubDate>%[2]s</pubDate>%[3]s</item>
</channel></rss>`, site.URL, published, entryContent)
		case "/tech/2026-12-11":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, issue)
		case "/articles/one":
			fmt.Fprint(w, article("Night buses are coming", busStory))
		case "/articles/two":
			fmt.Fprint(w, article("Spring arrives earlier", springStory))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)

	return site
}

// addExpander creates an expander with script switched on.
func addExpander(t *testing.T, ctx context.Context, settings store.ExpanderSettings, script string) int64 {
	t.Helper()
	st := services.From(ctx).Store
	if settings.Input == "" {
		settings.Input = domain.InputPage
	}
	id, err := st.CreateExpander(ctx, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	version, err := st.AddExpanderVersion(ctx, store.NewExpanderVersion{ExpanderID: id, Script: script, Tried: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ActivateExpanderVersion(ctx, id, version); err != nil {
		t.Fatal(err)
	}

	return id
}

func setDigest(t *testing.T, ctx context.Context, sourceID int64) {
	t.Helper()
	if _, err := services.From(ctx).Store.SetDigest(ctx, sourceID, true); err != nil {
		t.Fatal(err)
	}
}

// hostPattern matches the issue pages of a test site: patterns match the
// host without its port.
func hostPattern(*httptest.Server) string {
	return "127.0.0.1/tech/"
}

func ingestExpansion(itemID, expanderID int64, outcome domain.ExpansionOutcome) ingest.Expansion {
	return ingest.Expansion{ItemID: itemID, ExpanderID: expanderID, Outcome: outcome, Error: "boom", At: time.Now()}
}

func TestADigestEntryBecomesItsLinkedArticles(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	site := digestSite(t, "")
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	ctx := client.Context()
	setDigest(t, ctx, sourceID)
	// Test sites all live on 127.0.0.1, so the articles count as the
	// digest's own site.
	expanderID := addExpander(t, ctx, store.ExpanderSettings{Name: "Digest", URLPattern: hostPattern(site), AllowSameSite: true}, expand.Example)

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,images,enrich,summaries --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("failed_jobs", 0)

	var digestID int64
	if err := db.From(ctx).QueryRowContext(ctx, `select id from items where url like '%/tech/2026-12-11'`).Scan(&digestID); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("items", db.Values{"id": digestID, "state": "expanded"})
	client.AssertDatabaseHas("items", db.Values{
		"canonical_url": site.URL + "/articles/one", "state": "ready", "parent_item_id": digestID,
		"title": "Night buses are coming", "digest_section": "Transport", "digest_position": 1,
		"feed_content": "Six lines from April.", "source_id": sourceID,
	})
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/articles/two", "state": "ready", "digest_position": 2})
	client.AssertDatabaseCount("items", 3)
	client.AssertDatabaseHas("item_expansions", db.Values{"item_id": digestID, "expander_id": expanderID, "outcome": "expanded", "kept": 2, "new_items": 2})
	client.AssertDatabaseHas("expanders", db.Values{"id": expanderID, "health": "ok", "consecutive_failures": 0})

	runs, total, err := services.From(ctx).Store.ExpansionRuns(ctx, expanderID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(runs[0].Dropped) != 1 || runs[0].Dropped[0].Reason != "sponsor" {
		t.Errorf("runs = %+v, want one that dropped the sponsor", runs)
	}
	client.AssertDatabaseMissing("item_contents", db.Values{"item_id": digestID})

	var articleID int64
	if err := db.From(ctx).QueryRowContext(ctx, `select id from items where digest_position = 1`).Scan(&articleID); err != nil {
		t.Fatal(err)
	}
	stories, err := services.From(ctx).Store.StreamStories(ctx, 0, []int64{articleID}, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(stories) != 1 || stories[0].Source != "127.0.0.1" || stories[0].Via != "Digest" {
		t.Errorf("tile = %+v, want the article's site via the digest", stories)
	}
}

func TestAnEntryWithItsLinksInTheFeedIsExpandedWithoutFetchingItsPage(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	content := `<content:encoded><![CDATA[<ul><li><a href="/articles/one">Night buses</a></li><li><a href="/articles/two">Spring</a></li></ul>]]></content:encoded>`
	site := digestSite(t, content)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	ctx := client.Context()
	addExpander(t, ctx, store.ExpanderSettings{
		Name: "Feed links", URLPattern: hostPattern(site), SourceIDs: []int64{sourceID}, Input: domain.InputEntry, AllowSameSite: true,
	}, `
def expand(page):
    return [keep(a.attr("href"), title = a.text) for a in page.select("li a")]
`)

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,images,enrich,summaries --stop-when-empty").AssertSuccessful()

	client.AssertDatabaseHas("items", db.Values{"url": site.URL + "/tech/2026-12-11", "state": "expanded", "fetched_at": nil})
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/articles/one", "state": "ready", "title": "Night buses"})
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/articles/two", "state": "ready"})
}

func TestADigestThatCannotBeExpandedFailsInsteadOfBecomingAnArticle(t *testing.T) {
	cases := map[string]struct {
		script string
		want   string
		health string
	}{
		"no expander":  {want: "no expander matches this digest page"},
		"script error": {script: "def expand(page):\n    return page.nothing", want: `expander "Digest": expander script:`, health: "ok"},
		"nothing kept": {script: "def expand(page):\n    return []", want: `expander "Digest": the expander kept no link`, health: "ok"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			client := tests.New(t, laraveltest.Queue("database"))
			site := digestSite(t, "")
			sourceID := addSource(t, client, site.URL+"/feed.xml")
			ctx := client.Context()
			setDigest(t, ctx, sourceID)
			var expanderID int64
			if c.script != "" {
				expanderID = addExpander(t, ctx, store.ExpanderSettings{Name: "Digest", URLPattern: hostPattern(site), AllowSameSite: true}, c.script)
			}

			client.Command("fetcher:run --once").AssertSuccessful()
			client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()

			var state, message string
			err := db.From(ctx).QueryRowContext(ctx, `select state, error from items where url like '%/tech/2026-12-11'`).Scan(&state, &message)
			if err != nil {
				t.Fatal(err)
			}
			if state != "failed" || len(message) < len(c.want) || message[:len(c.want)] != c.want {
				t.Errorf("digest is %s with %q, want failed with %q…", state, message, c.want)
			}
			client.AssertDatabaseCount("items", 1)
			client.AssertDatabaseCount("item_contents", 0)
			if expanderID != 0 {
				client.AssertDatabaseHas("expanders", db.Values{"id": expanderID, "consecutive_failures": 1, "health": c.health})
			}
		})
	}
}

func TestAnExpanderFailingThreeTimesInARowIsMarkedFailing(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	st := services.From(ctx).Store
	sourceID := addSource(t, client, "https://digest.example/feed.xml")
	expanderID := addExpander(t, ctx, store.ExpanderSettings{Name: "Digest", URLPattern: "digest.example/"}, expand.Example)

	var itemID int64
	for i := range 3 {
		err := db.From(ctx).QueryRowContext(ctx, `insert into items (source_id, url, canonical_url, state, created_at, updated_at)
			values ($1, $2, $2, 'failed', now(), now()) returning id`, sourceID, fmt.Sprintf("https://digest.example/%d", i)).Scan(&itemID)
		if err != nil {
			t.Fatal(err)
		}
		run := ingestExpansion(itemID, expanderID, domain.ExpansionFailed)
		if err := st.SaveExpansion(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	client.AssertDatabaseHas("expanders", db.Values{"id": expanderID, "health": "failing", "consecutive_failures": 3})

	if err := st.SaveExpansion(ctx, ingestExpansion(itemID, expanderID, domain.ExpansionExpanded)); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("expanders", db.Values{"id": expanderID, "health": "ok", "consecutive_failures": 0, "last_error": nil})
}

func TestADigestPageThatFailsDoesNotFallBackToItsFeedEntry(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	content := `<content:encoded><![CDATA[<p>` + busStory + `</p>]]></content:encoded>`
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed.xml" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel><title>Digest</title>
<item><title>Issue</title><link>%[1]s/tech/1</link>%[2]s</item></channel></rss>`, site.URL, content)
	}))
	t.Cleanup(site.Close)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	setDigest(t, client.Context(), sourceID)

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()

	client.AssertDatabaseHas("items", db.Values{"url": site.URL + "/tech/1", "state": "failed", "error": "HTTP 404 Not Found"})
	client.AssertDatabaseCount("item_contents", 0)
}

func TestADigestPageThatReservesTextAndDataMiningFailsInsteadOfBecomingAnArticle(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Digest</title>
<item><title>Issue</title><link>%[1]s/tech/1</link><description>Buses and spring in one issue of the digest, with many links to read.</description></item></channel></rss>`, site.URL)
		case "/tech/1":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("tdm-reservation", "1")
			fmt.Fprint(w, `<html><body><article><a href="/articles/one">Night buses</a></article></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	ctx := client.Context()
	setDigest(t, ctx, sourceID)
	addExpander(t, ctx, store.ExpanderSettings{Name: "Digest", URLPattern: hostPattern(site), AllowSameSite: true}, expand.Example)

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()

	client.AssertDatabaseHas("items", db.Values{"url": site.URL + "/tech/1", "state": "failed",
		"error": "this digest page reserves text and data mining, so it isn't expanded"})
	client.AssertDatabaseCount("items", 1)
}
