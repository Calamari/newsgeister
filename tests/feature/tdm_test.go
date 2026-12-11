package feature_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/domain"
	"app/tests"
)

// reservingSite reserves text and data mining in each of TDMRep's three
// ways: /articles/file in its tdmrep.json, /articles/header with the
// response header, /articles/meta with the meta tag (the file says 0 for
// it: the tag supersedes the file). /articles/free has no reservation;
// /articles/lifted sends the header, but its meta tag says 0, which
// supersedes the header.
func reservingSite(t *testing.T, robots string) (*httptest.Server, *sync.Map) {
	t.Helper()
	agents := &sync.Map{}
	long := strings.Repeat("The council met again and talked for a long time about the night buses. ", 12)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agents.Store(r.URL.Path, r.Header.Get("User-Agent"))
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, robots)
		case "/.well-known/tdmrep.json":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `[{"location": "/articles/file*", "tdm-reservation": 1, "tdm-policy": "https://rights.example/policy.json"},
				{"location": "/*", "tdm-reservation": 0}]`)
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			var entries strings.Builder
			for _, slug := range []string{"file", "header", "meta", "free", "lifted"} {
				fmt.Fprintf(&entries, `<item><title>Story %[2]s</title><link>%[1]s/articles/%[2]s</link><guid>%[1]s/articles/%[2]s</guid>
<pubDate>%[3]s</pubDate><description>%[4]s</description></item>`, server.URL, slug, time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z), long)
			}
			fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Reserving Gazette</title><link>`+server.URL+
				`</link>`+entries.String()+`</channel></rss>`)
		case "/articles/header":
			w.Header().Set("tdm-reservation", "1")
			fallthrough
		case "/articles/file", "/articles/free":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, article("Night buses "+r.URL.Path, busStory))
		case "/articles/meta":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, strings.Replace(article("Spring", springStory), "<head>", `<head><meta name="tdm-reservation" content="1">`, 1))
		case "/articles/lifted":
			w.Header().Set("tdm-reservation", "1")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, strings.Replace(article("Lifted", springStory+busStory), "<head>", `<head><meta name="tdm-reservation" content="0">`, 1))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	return server, agents
}

type tdmItem struct {
	ID       int64
	State    string
	Reserved bool
	Feed     string
	Content  bool
	Scored   bool
}

func tdmItems(t *testing.T, client *laraveltest.Client) map[string]tdmItem {
	t.Helper()
	ctx := client.Context()
	rows, err := db.From(ctx).QueryContext(ctx, `
		select i.id, i.url, i.state, i.tdm_reserved, coalesce(i.feed_content, ''),
			exists (select from item_contents c where c.item_id = i.id),
			exists (select from item_enrichments e where e.item_id = i.id) or exists (select from item_scores s where s.item_id = i.id)
		from items i`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	items := map[string]tdmItem{}
	for rows.Next() {
		var it tdmItem
		var url string
		if err := rows.Scan(&it.ID, &url, &it.State, &it.Reserved, &it.Feed, &it.Content, &it.Scored); err != nil {
			t.Fatal(err)
		}
		items[url[strings.LastIndex(url, "/")+1:]] = it
	}

	return items
}

func TestReservedArticlesKeepTheirTitleLinkAndExcerptOnly(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	site, agents := reservingSite(t, "User-agent: *\nAllow: /\n")
	sourceID := addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,enrich,summaries,labels --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("failed_jobs", 0)

	items := tdmItems(t, client)
	for _, slug := range []string{"file", "header", "meta"} {
		it := items[slug]
		if it.State != "ready" || !it.Reserved || it.Content || it.Scored {
			t.Errorf("%s: want ready, reserved, without text or scores: %+v", slug, it)
		}
		if n := utf8.RuneCountInString(it.Feed); n == 0 || n > domain.ExcerptLength {
			t.Errorf("%s keeps %d characters of its feed entry", slug, n)
		}
	}
	for _, slug := range []string{"free", "lifted"} {
		if it := items[slug]; it.State != "ready" || it.Reserved || !it.Content || !it.Scored {
			t.Errorf("%s: want ready with its text and scores: %+v", slug, it)
		}
	}
	// No raw HTML of a reserved page is kept.
	client.AssertDatabaseHas("items", db.Values{"id": items["header"].ID, "fetched_at": nil})
	client.AssertDatabaseMissing("items", db.Values{"id": items["free"].ID, "fetched_at": nil})

	// Fetched as any page: the bot's user agent, after robots.txt.
	agent, _ := agents.Load("/.well-known/tdmrep.json")
	if s, _ := agent.(string); !strings.HasPrefix(s, "NewsGeisterBot/") {
		t.Errorf("tdmrep.json was fetched as %q", agent)
	}

	client.AssertDatabaseMissing("sources", db.Values{"id": sourceID, "tdm_reserved_at": nil})
	client.AssertDatabaseHas("sources", db.Values{"id": sourceID, "tdm_policy": "https://rights.example/policy.json"})
	admin := client.Create(factories.User.State(factories.Admin))
	client.ActingAs(&admin).Get(fmt.Sprintf("/admin/sources/%d", sourceID)).AssertOK().AssertProp("source.itemsReserved", 3.0)

	// The stream shows a reserved story with its excerpt, like any other.
	reader := person(t, client, "reader")
	follow(t, client, reader.ID, sourceID, "filter")
	stories := streamOf(t, client.ActingAs(&reader), "/stream")
	found := false
	for _, s := range stories {
		if s.ID == items["meta"].ID {
			found = true
			if utf8.RuneCountInString(s.What) > domain.ExcerptLength {
				t.Errorf("the tile shows %d characters", utf8.RuneCountInString(s.What))
			}
		}
	}
	if !found {
		t.Error("the reserved story isn't in the stream")
	}
}

func TestATDMFileRobotsDisallowsIsNotRead(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	site, agents := reservingSite(t, "User-agent: *\nDisallow: /.well-known/\n")
	addSource(t, client, site.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,enrich,summaries,labels --stop-when-empty").AssertSuccessful()
	if _, ok := agents.Load("/.well-known/tdmrep.json"); ok {
		t.Error("tdmrep.json was fetched although robots.txt disallows it")
	}
	items := tdmItems(t, client)
	if items["file"].Reserved || !items["header"].Reserved || !items["meta"].Reserved {
		t.Errorf("without the file, the header and the meta tag still reserve: %+v", items)
	}
}

// A tdmrep.json that answers with a server error leaves the reservation
// unknown: no article text is stored and no model reads it; the item
// waits to be tried again.
func TestAnUnknownTDMFileKeepsTheArticleWaiting(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	long := strings.Repeat("The council met again and talked for a long time about the night buses. ", 12)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(w, "User-agent: *\nAllow: /\n")
		case "/.well-known/tdmrep.json":
			w.WriteHeader(http.StatusBadGateway)
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Flaky Gazette</title><link>%[1]s</link>
<item><title>Story one</title><link>%[1]s/articles/one</link><guid>%[1]s/articles/one</guid><pubDate>%[2]s</pubDate>
<description>%[3]s</description></item></channel></rss>`, server.URL, time.Now().Add(-time.Hour).UTC().Format(time.RFC1123Z), long)
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, article("Night buses", busStory))
		}
	}))
	t.Cleanup(server.Close)
	addSource(t, client, server.URL+"/feed.xml")

	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default,enrich,summaries,labels --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("failed_jobs", 0)
	it := tdmItems(t, client)["one"]
	if it.State != "discovered" || it.Content || it.Scored || it.Reserved {
		t.Errorf("with the reservation unknown: %+v, want discovered, without text or scores", it)
	}
	client.AssertDatabaseHas("items", db.Values{"id": it.ID, "fetched_at": nil})
}
