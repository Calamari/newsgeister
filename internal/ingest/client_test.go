package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/internal/domain"
)

const rss = `<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>Stadtbote</title><link>https://stadtbote.example/</link><language>de-DE</language>
<item>
  <title>Night buses are coming</title>
  <link>/2026/night-buses?utm_source=rss&amp;id=7</link>
  <guid isPermaLink="false">nb-7</guid>
  <author>mara@stadtbote.example (Mara Klein)</author>
  <pubDate>Thu, 10 Dec 2026 06:40:00 +0100</pubDate>
  <enclosure url="https://stadtbote.example/bus.jpg" type="image/jpeg" length="1"/>
</item>
<item><title>No link at all</title><description>skipped</description></item>
</channel></rss>`

const atom = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xml:lang="en">
  <title>Tech Weekly</title>
  <link href="https://tech.example/"/>
  <entry>
    <title>A new chip</title>
    <link rel="alternate" href="https://tech.example/chip#comments"/>
    <id>tag:tech.example,2026:chip</id>
    <author><name>Jonas</name></author>
    <updated>2026-12-09T10:00:00Z</updated>
  </entry>
</feed>`

func testClient() *Client {
	cfg := Defaults()
	cfg.HostDelay = 0
	cfg.AllowPrivateNetworks = true
	cfg.MaxBodyBytes = 64 << 10

	return NewClient(cfg)
}

func serve(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return server
}

func TestFetchFeedReadsRSS(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/feed" {
			w.Header().Set("ETag", `"v1"`)
			w.Write([]byte(rss))
			return
		}
		http.NotFound(w, r)
	})

	feed, err := testClient().FetchFeed(context.Background(), domain.Source{URL: server.URL + "/feed"})
	if err != nil {
		t.Fatal(err)
	}

	if feed.Kind != domain.KindRSS || feed.Title != "Stadtbote" || feed.Language != "de" || feed.ETag != `"v1"` {
		t.Errorf("feed = %+v", feed)
	}
	if len(feed.Entries) != 1 {
		t.Fatalf("got %d entries, want 1 (the entry without a link is skipped): %+v", len(feed.Entries), feed.Entries)
	}
	entry := feed.Entries[0]
	if want := server.URL + "/2026/night-buses?id=7"; entry.CanonicalURL != want {
		t.Errorf("canonical URL = %q, want %q", entry.CanonicalURL, want)
	}
	if entry.GUID != "nb-7" || entry.Title != "Night buses are coming" || entry.ImageURL != "https://stadtbote.example/bus.jpg" {
		t.Errorf("entry = %+v", entry)
	}
	if entry.PublishedAt == nil || !entry.PublishedAt.Equal(time.Date(2026, 12, 10, 5, 40, 0, 0, time.UTC)) {
		t.Errorf("published = %v", entry.PublishedAt)
	}
}

func TestFetchFeedReadsAtom(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(atom)) })

	feed, err := testClient().FetchFeed(context.Background(), domain.Source{URL: server.URL + "/atom"})
	if err != nil {
		t.Fatal(err)
	}

	if feed.Kind != domain.KindAtom || feed.Language != "en" || len(feed.Entries) != 1 {
		t.Fatalf("feed = %+v", feed)
	}
	entry := feed.Entries[0]
	if entry.CanonicalURL != "https://tech.example/chip" || entry.Author != "Jonas" || entry.PublishedAt == nil {
		t.Errorf("entry = %+v", entry)
	}
}

func TestFetchFeedKeepsOnlyWebLinksForSiteAndImage(t *testing.T) {
	feedXML := `<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>Odd</title><link>javascript:alert(1)</link>
<item>
  <title>Story</title><link>https://odd.example/story</link>
  <enclosure url="data:image/png;base64,AAAA" type="image/png" length="1"/>
</item>
</channel></rss>`
	server := serve(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(feedXML)) })

	feed, err := testClient().FetchFeed(context.Background(), domain.Source{URL: server.URL + "/feed"})
	if err != nil {
		t.Fatal(err)
	}
	if feed.SiteURL != "" || len(feed.Entries) != 1 || feed.Entries[0].ImageURL != "" {
		t.Errorf("site URL = %q, entries = %+v; want no site or image URL", feed.SiteURL, feed.Entries)
	}
}

func TestFetchFeedRejectsABrokenFeed(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><body>We moved!</body></html>"))
	})

	_, err := testClient().FetchFeed(context.Background(), domain.Source{URL: server.URL + "/feed"})
	if err == nil || !strings.Contains(err.Error(), "parse feed") {
		t.Errorf("err = %v, want a parse error", err)
	}
}

func TestFetchFeedSendsAConditionalGet(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` && r.Header.Get("If-Modified-Since") != "" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Write([]byte(rss))
	})
	src := domain.Source{URL: server.URL + "/feed", ETag: `"v1"`, LastModified: "Thu, 10 Dec 2026 06:00:00 GMT"}

	feed, err := testClient().FetchFeed(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}

	if !feed.NotModified || feed.ETag != `"v1"` || len(feed.Entries) != 0 {
		t.Errorf("feed = %+v, want not modified", feed)
	}
}

func TestGetSendsTheBotUserAgentAndNothingPersonal(t *testing.T) {
	var got http.Header
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" {
			got = r.Header.Clone()
		}
	})

	if _, err := testClient().Get(context.Background(), server.URL+"/page", nil, 0); err != nil {
		t.Fatal(err)
	}

	if ua := got.Get("User-Agent"); !strings.HasPrefix(ua, "NewsGeisterBot/") {
		t.Errorf("User-Agent = %q", ua)
	}
	for _, name := range []string{"Cookie", "Referer", "Authorization"} {
		if got.Get(name) != "" {
			t.Errorf("sent %s", name)
		}
	}
}

func TestGetHonoursRobotsTxt(t *testing.T) {
	requested := false
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: NewsGeisterBot\nDisallow: /private/\n\nUser-agent: *\nDisallow: /\n"))
		default:
			requested = true
		}
	})
	client := testClient()

	_, err := client.Get(context.Background(), server.URL+"/private/feed", nil, 0)
	if !errors.Is(err, ErrRobotsDisallowed) {
		t.Errorf("err = %v, want ErrRobotsDisallowed", err)
	}
	if requested {
		t.Error("the disallowed page was requested")
	}
	if _, err := client.Get(context.Background(), server.URL+"/public/feed", nil, 0); err != nil {
		t.Errorf("our group allows /public/: %v", err)
	}
}

func TestRobotsTxtServerErrorsDisallowForAWhile(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.Error(w, "down", http.StatusServiceUnavailable)
		}
	})

	_, err := testClient().Get(context.Background(), server.URL+"/feed", nil, 0)
	if !errors.Is(err, ErrRobotsDisallowed) {
		t.Errorf("err = %v, want ErrRobotsDisallowed", err)
	}
}

func TestGetFollowsRedirects(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
			return
		}
		w.Write([]byte("moved here"))
	})

	res, err := testClient().Get(context.Background(), server.URL+"/old", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	if res.URL.Path != "/new" || string(res.Body) != "moved here" {
		t.Errorf("got %s %q", res.URL, res.Body)
	}
}

func TestGetRefusesOversizedBodies(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("x", 65<<10)))
	})

	_, err := testClient().Get(context.Background(), server.URL+"/huge", nil, 0)
	if !errors.Is(err, ErrBodyTooLarge) {
		t.Errorf("err = %v, want ErrBodyTooLarge", err)
	}
}

func TestGetReportsHTTPErrors(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/robots.txt" {
			http.Error(w, "nope", http.StatusGone)
		}
	})

	_, err := testClient().Get(context.Background(), server.URL+"/feed", nil, 0)
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusGone || !IsPermanent(err) {
		t.Errorf("err = %v, want a permanent HTTP 410", err)
	}
}

func TestGetRefusesPrivateNetworksByDefault(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {})
	cfg := Defaults()
	cfg.HostDelay = 0

	_, err := NewClient(cfg).Get(context.Background(), server.URL+"/feed", nil, 0)
	if err == nil || !IsPermanent(err) {
		t.Errorf("err = %v, want a permanent refusal of 127.0.0.1", err)
	}
}
