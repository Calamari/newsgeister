package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"code.dny.dev/ssrf"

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

	return NewClient(cfg, nil)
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

func TestGetChecksTheRobotsTxtOfARedirectTarget(t *testing.T) {
	requested := false
	target := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nDisallow: /private/\n"))
		default:
			requested = true
		}
	})
	start := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/go" {
			http.Redirect(w, r, target.URL+"/private/page", http.StatusFound)
		}
	})

	_, err := testClient().Get(context.Background(), start.URL+"/go", nil, 0)
	if !errors.Is(err, ErrRobotsDisallowed) || requested {
		t.Errorf("err = %v, requested = %v; want the redirect target refused by its robots.txt", err, requested)
	}
}

func TestGetGivesUpAfterTooManyRedirects(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/robots.txt" {
			http.Redirect(w, r, r.URL.Path+"x", http.StatusFound)
		}
	})

	_, err := testClient().Get(context.Background(), server.URL+"/loop", nil, 0)
	if !errors.Is(err, ErrTooManyRedirects) || !IsPermanent(err) {
		t.Errorf("err = %v, want a permanent ErrTooManyRedirects", err)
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

	_, err := NewClient(cfg, nil).Get(context.Background(), server.URL+"/feed", nil, 0)
	if err == nil || !IsPermanent(err) {
		t.Errorf("err = %v, want a permanent refusal of 127.0.0.1", err)
	}
}

// forwardProxy is an HTTP proxy that answers every request itself: robots.txt
// is missing, /moved redirects to movedTo, anything else is a page.
func forwardProxy(t *testing.T, movedTo string) (*url.URL, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	proxy := serve(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.String())
		mu.Unlock()
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/moved":
			http.Redirect(w, r, movedTo, http.StatusFound)
		default:
			w.Write([]byte("page"))
		}
	})
	u, _ := url.Parse(proxy.URL)

	return u, &seen
}

func TestGetIgnoresTheEnvironmentsProxy(t *testing.T) {
	proxy, seen := forwardProxy(t, "")
	t.Setenv("HTTP_PROXY", proxy.String())
	t.Setenv("HTTPS_PROXY", proxy.String())
	cfg := Defaults()
	cfg.HostDelay = 0
	cfg.Timeout = 2 * time.Second

	_, err := NewClient(cfg, nil).Get(context.Background(), "http://10.1.2.3/feed", nil, 0)
	if err == nil || !IsPermanent(err) || len(*seen) > 0 {
		t.Errorf("err = %v, proxy saw %v; want a permanent refusal without the proxy", err, *seen)
	}
}

func TestGetChecksTargetsBeforeHandingThemToTheProxy(t *testing.T) {
	proxy, seen := forwardProxy(t, "http://10.1.2.3/secret")
	cfg := Defaults()
	cfg.HostDelay = 0
	cfg.HTTPProxy = proxy

	_, err := NewClient(cfg, nil).Get(context.Background(), "http://10.1.2.3/feed", nil, 0)
	if !errors.Is(err, ssrf.ErrProhibitedIP) || !IsPermanent(err) || len(*seen) > 0 {
		t.Errorf("err = %v, proxy saw %v; want a permanent refusal of 10.1.2.3", err, *seen)
	}

	*seen = nil
	_, err = NewClient(cfg, nil).Get(context.Background(), "http://93.184.215.14/moved", nil, 0)
	if !errors.Is(err, ssrf.ErrProhibitedIP) || slices.ContainsFunc(*seen, func(u string) bool { return strings.Contains(u, "10.1.2.3") }) {
		t.Errorf("err = %v, proxy saw %v; want the redirect to 10.1.2.3 refused", err, *seen)
	}
}

func TestARedirectToAnotherHostTakesThatHostsTurn(t *testing.T) {
	proxy, _ := forwardProxy(t, "http://93.184.215.15/page")
	cfg := Defaults()
	cfg.HostDelay = 0
	cfg.HTTPProxy = proxy
	turns := &memoryTurns{hosts: map[string]memoryTurn{}}

	res, err := NewClient(cfg, turns).Get(context.Background(), "http://93.184.215.14/moved", nil, 0)
	if err != nil {
		t.Fatal(err)
	}

	if res.URL.String() != "http://93.184.215.15/page" || !slices.Equal(turns.taken, []string{"93.184.215.14", "93.184.215.15"}) {
		t.Errorf("ended at %s after turns at %v, want a turn at each host", res.URL, turns.taken)
	}
}
