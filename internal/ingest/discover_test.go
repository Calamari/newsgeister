package ingest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func discoverySite(t *testing.T) *httptest.Server {
	t.Helper()
	now := time.Now().UTC()
	rss := func(title string, n int) string {
		items := ""
		for i := range n {
			items += fmt.Sprintf(`<item><title>%s %d</title><link>https://example.com/%s/%d</link><pubDate>%s</pubDate></item>`,
				title, i, title, i, now.Add(-time.Duration(i)*12*time.Hour).Format(time.RFC1123Z))
		}
		return `<?xml version="1.0"?><rss version="2.0"><channel><title>` + title + `</title>` + items + `</channel></rss>`
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	mux.HandleFunc("/sections", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<html><head><title>Coast</title>
			<link rel="alternate" type="application/rss+xml" title="Politics" href="/politics.xml">
			<link rel="alternate" type="application/rss+xml" title="All" href="https://`+"127.0.0.1"+`/unused">
			<link rel="alternate" type="application/atom+xml" href="/all.atom">
			<link rel="stylesheet" href="/style.css">
		</head><body>news</body></html>`)
	})
	mux.HandleFunc("/politics.xml", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, rss("Politics", 4)) })
	mux.HandleFunc("/all.atom", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>All</title>
			<entry><title>One</title><link href="https://example.com/one"/><updated>`+now.Format(time.RFC3339)+`</updated></entry></feed>`)
	})
	mux.HandleFunc("/plain", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `<html><body>no feed links</body></html>`) })
	mux.HandleFunc("/feed.xml", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, rss("Common", 20)) })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server
}

func TestDiscoverReadsAFeedAddress(t *testing.T) {
	site := discoverySite(t)

	options, err := testClient().Discover(context.Background(), site.URL+"/politics.xml", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(options) != 1 || options[0].Title != "Politics" || options[0].URL != site.URL+"/politics.xml" {
		t.Fatalf("options = %+v", options)
	}
	if got := options[0].StoriesPerWeek; got == nil || *got != 14 {
		t.Errorf("stories a week = %v, want 14 (one every 12 hours)", got)
	}
	if options[0].Entries[0].Title != "Politics 0" {
		t.Errorf("entries start with %q, want the newest", options[0].Entries[0].Title)
	}
}

func TestDiscoverOffersTheSectionFeedsAPageLinks(t *testing.T) {
	site := discoverySite(t)

	options, err := testClient().Discover(context.Background(), site.URL+"/sections", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, o := range options {
		titles = append(titles, o.Title)
	}
	if len(options) != 2 || titles[0] != "Politics" || titles[1] != "All" {
		t.Errorf("titles = %v, want the two feeds that answer", titles)
	}
}

func TestDiscoverTriesCommonFeedPaths(t *testing.T) {
	site := discoverySite(t)

	options, err := testClient().Discover(context.Background(), site.URL+"/plain", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(options) != 1 || options[0].URL != site.URL+"/feed.xml" {
		t.Fatalf("options = %+v", options)
	}
	if got := options[0].StoriesPerWeek; got == nil || *got != 14 {
		t.Errorf("stories a week = %v, want 14", got)
	}
}

func TestDiscoverFindsNothingOnASiteWithoutFeeds(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<html><body>hello</body></html>`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	_, err := testClient().Discover(context.Background(), server.URL+"/", time.Now())
	if !errors.Is(err, ErrNoFeed) {
		t.Errorf("err = %v, want ErrNoFeed", err)
	}
}
