package feature_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"

	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/services"
	"app/tests"
)

// testSite is a news site served by httptest that counts the 304 answers to
// conditional requests for its feed.
type testSite struct {
	*httptest.Server
	notModified atomic.Int32
	hits        atomic.Int32
}

func (s *testSite) requests() int { return int(s.hits.Load()) }

// newsSite serves a feed (with an ETag) with three articles: two different
// stories and a copy of the first under another address.
func newsSite(t *testing.T) *testSite {
	t.Helper()

	pages := map[string]string{
		"/robots.txt":     "User-agent: *\nAllow: /\n",
		"/":               `<html><head><title>Test Gazette</title><link rel="alternate" type="application/rss+xml" href="/feed.xml"></head><body></body></html>`,
		"/articles/one":   article("Night buses are coming", busStory),
		"/articles/two":   article("Spring arrives earlier", springStory),
		"/articles/three": article("Night buses: the plan", busStory),
	}

	site := &testSite{}
	site.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site.hits.Add(1)
		if r.URL.Path == "/feed.xml" {
			if r.Header.Get("If-None-Match") == `"v1"` {
				site.notModified.Add(1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Header().Set("ETag", `"v1"`)
			fmt.Fprint(w, feed(site.URL))
			return
		}
		page, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	}))
	t.Cleanup(site.Close)

	return site
}

func feed(base string) string {
	published := time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z)
	var entries strings.Builder
	for _, slug := range []string{"one", "two", "three"} {
		fmt.Fprintf(&entries, `<item><title>Article %[2]s</title><link>%[1]s/articles/%[2]s?utm_source=rss</link>
<guid>%[1]s/articles/%[2]s</guid><pubDate>%[3]s</pubDate></item>`, base, slug, published)
	}

	return `<?xml version="1.0"?><rss version="2.0"><channel><title>Test Gazette</title><link>` + base +
		`</link><language>en</language>` + entries.String() + `</channel></rss>`
}

const (
	busStory = `<p>The city council voted on Tuesday evening for a new night bus network. Six lines will run
between midnight and five in the morning from April, connecting the old town with the university, the
harbour and the three largest housing estates.</p><p>The network is paid for by a higher parking fee in
the centre, which rises from two to three euros an hour. The transport company expects about four thousand
passengers a night and will hire forty drivers.</p>`
	springStory = `<p>Spring now arrives eleven days earlier than it did in 1990, long-term records from three
hundred weather stations show. Apple trees blossom earlier, and late frosts do more damage to the harvest.</p>
<p>The national weather service presented its annual report on Wednesday morning. Its scientists expect the
trend to continue and advise farmers to plant frost-resistant varieties where they can.</p>`
)

func article(title, body string) string {
	return `<!doctype html><html lang="en"><head><title>` + title + `</title></head><body><nav>Home · World · Sport</nav><article><h1>` +
		title + `</h1>` + body + `</article><footer>Imprint</footer></body></html>`
}

func addSource(t *testing.T, client *laraveltest.Client, url string) int64 {
	t.Helper()

	ctx := client.Context()
	err := services.From(ctx).Store.UpsertSource(ctx, store.SeedSource{URL: url, Kind: domain.KindRSS})
	if err != nil {
		t.Fatal(err)
	}

	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from sources where url = $1", url).Scan(&id); err != nil {
		t.Fatal(err)
	}

	return id
}

func itemStates(t *testing.T, ctx context.Context) map[string]string {
	t.Helper()

	rows, err := db.From(ctx).QueryContext(ctx, "select canonical_url, state from items")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	states := map[string]string{}
	for rows.Next() {
		var url, state string
		if err := rows.Scan(&url, &state); err != nil {
			t.Fatal(err)
		}
		states[url[strings.Index(url, "/articles/"):]] = state
	}

	return states
}

func TestTheFetcherAndWorkerTakeFeedEntriesToReadyItems(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	site := newsSite(t)
	sourceID := addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful().AssertErrorOutputContains("3 new items")
	client.AssertDatabaseCount("items", 3)
	client.AssertDatabaseCount("jobs", 3)
	client.AssertDatabaseHas("sources", db.Values{"id": sourceID, "title": "Test Gazette", "consecutive_failures": 0, "health": "ok"})

	client.Command("queue:work --queue=default,images,enrich,summaries --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 0)
	client.AssertDatabaseCount("failed_jobs", 0)

	states := itemStates(t, client.Context())
	want := map[string]string{"/articles/one": "ready", "/articles/two": "ready", "/articles/three": "duplicate"}
	for path, state := range want {
		if states[path] != state {
			t.Errorf("%s is %q, want %q (all: %v)", path, states[path], state, states)
		}
	}

	client.AssertDatabaseCount("item_contents", 3)
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/articles/one", "duplicate_of": nil})

	var original, copyOf, cluster int64
	ctx := client.Context()
	err := db.From(ctx).QueryRowContext(ctx, `select
			(select id from items where canonical_url like '%/one'),
			(select duplicate_of from items where canonical_url like '%/three'),
			(select cluster_id from items where canonical_url like '%/three')`).Scan(&original, &copyOf, &cluster)
	if err != nil {
		t.Fatal(err)
	}
	if copyOf != original || cluster != original {
		t.Errorf("the copy points to %d (cluster %d), want the original %d", copyOf, cluster, original)
	}

	var fetchedAt time.Time
	if err := db.From(ctx).QueryRowContext(ctx, "select fetched_at from items where id = $1", original).Scan(&fetchedAt); err != nil {
		t.Fatal(err)
	}
	client.Disk("local").AssertExists(ingest.RawKey(original, fetchedAt))
}

func TestAnUnchangedFeedIsNotProcessedAgain(t *testing.T) {
	client := tests.New(t)
	site := newsSite(t)
	sourceID := addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()
	ctx := client.Context()
	if err := services.From(ctx).Store.ScheduleNow(ctx, sourceID, time.Now()); err != nil {
		t.Fatal(err)
	}
	client.Command("fetcher:run --once").AssertSuccessful().AssertErrorOutputContains("0 new items")

	client.AssertDatabaseCount("items", 3)
	client.AssertDatabaseHas("sources", db.Values{"id": sourceID, "etag": `"v1"`, "consecutive_failures": 0})
	if n := site.notModified.Load(); n != 1 {
		t.Errorf("the feed answered 304 %d times, want once for the second fetch", n)
	}
}

func TestAFailingFeedBacksOffAndRecordsTheError(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"INGEST_FAILURES_UNTIL_FAILING": "1"}))
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	t.Cleanup(site.Close)
	sourceID := addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful().AssertErrorOutputContains("1 failed")

	client.AssertDatabaseHas("sources", db.Values{
		"id": sourceID, "health": "failing", "consecutive_failures": 1, "last_error": "HTTP 500 Internal Server Error",
	})
	client.AssertDatabaseCount("items", 0)

	var backedOff bool
	ctx := client.Context()
	err := db.From(ctx).QueryRowContext(ctx, "select next_fetch_at > now() + interval '9 minutes' from sources").Scan(&backedOff)
	if err != nil {
		t.Fatal(err)
	}
	if !backedOff {
		t.Error("the next fetch is less than the minimum interval away")
	}
}

func TestArticlesThatCannotBeFetchedFailWithTheirError(t *testing.T) {
	client := tests.New(t)
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/feed.xml" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprint(w, feed(site.URL))
	}))
	t.Cleanup(site.Close)
	addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()

	client.AssertDatabaseCount("items", 3)
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/articles/one", "state": "failed", "error": "HTTP 404 Not Found"})
	client.AssertDatabaseCount("item_contents", 0)
}

func TestStoredHTMLIsExtractedWithItsOriginalCharsetAndAddress(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	sourceID := addSource(t, client, "https://zeitung.example/feed.xml")

	fetchedAt := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `
		insert into items (source_id, url, canonical_url, state, fetched_at, fetched_url, content_type, created_at, updated_at)
		values ($1, 'https://zeitung.example/r/42', 'https://zeitung.example/r/42', 'fetched', $2,
			'https://zeitung.example/2026/gruesse', 'text/html; charset=windows-1251', now(), now())
		returning id`, sourceID, fetchedAt).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	// Windows-1251 without a charset in the page: only the stored content
	// type says so ("Привет из Москвы").
	page := "<html><body><article><h1>\xcf\xf0\xe8\xe2\xe5\xf2</h1><p>" +
		strings.Repeat("\xcf\xf0\xe8\xe2\xe5\xf2 \xe8\xe7 \xcc\xee\xf1\xea\xe2\xfb und viele Worte mehr. ", 30) +
		`</p><p><a href="kontakt">Kontakt</a></p></article></body></html>`
	if err := storage.Use("local").Put(ctx, ingest.RawKey(id, fetchedAt), []byte(page)); err != nil {
		t.Fatal(err)
	}

	client.Attempt(jobs.ProcessItem{ItemID: id}).AssertSucceeded()

	var text, html string
	if err := db.From(ctx).QueryRowContext(ctx, "select text, html from item_contents where item_id = $1", id).Scan(&text, &html); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Привет из Москвы") || !strings.Contains(html, "https://zeitung.example/2026/kontakt") {
		t.Errorf("text %q…, html %q…: want the Windows-1251 text decoded and links resolved against the fetched address", text[:40], html[:min(len(html), 200)])
	}
}
