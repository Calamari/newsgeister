package ingest

import (
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"app/internal/domain"
	"app/internal/ingest/expand"
)

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func TestExpanderPattern(t *testing.T) {
	cases := []struct {
		pattern, url string
		match        bool
	}{
		{"tldr.tech/*/20*", "https://tldr.tech/tech/2026-12-11", true},
		{"tldr.tech/*/20*", "https://tldr.tech/ai/2026-12-11", true},
		{"tldr.tech/*/20*", "https://tldr.tech/blog/post", false},
		{"https://TLDR.tech/tech/", "https://tldr.tech/tech/2026-12-11", true},
		{"tldr.tech/tech/$", "https://tldr.tech/tech/2026-12-11", false},
		{"tldr.tech/tech/$", "https://tldr.tech/tech/", true},
		{"tldr.tech", "https://tldr.tech/anything?x=1", true},
		{"tldr.tech/tech/", "https://www.tldr.tech/tech/2026", false},
		{"news.example/issue?id=*", "https://news.example/issue?id=7", true},
	}
	for _, c := range cases {
		pattern, err := ExpanderPattern(c.pattern)
		if err != nil {
			t.Fatalf("%q: %v", c.pattern, err)
		}
		if got := pattern.MatchString(PatternTarget(mustURL(t, c.url))); got != c.match {
			t.Errorf("%q on %q = %v, want %v", c.pattern, c.url, got, c.match)
		}
	}

	for _, bad := range []string{"", "/tech/", "*.tldr.tech/"} {
		if _, err := ExpanderPattern(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

func TestMatchExpanderPrefersTheSourcesOwnThenTheLongestPattern(t *testing.T) {
	version := int64(1)
	expanders := []domain.Expander{
		{ID: 1, Name: "any tldr", URLPattern: "tldr.tech/", Input: domain.InputPage, VersionID: &version},
		{ID: 2, Name: "tech", URLPattern: "tldr.tech/tech/", Input: domain.InputPage, VersionID: &version},
		{ID: 3, Name: "source 7", URLPattern: "tldr.tech/", SourceIDs: []int64{7}, Input: domain.InputPage, VersionID: &version},
		{ID: 4, Name: "entry", URLPattern: "tldr.tech/tech/2026", Input: domain.InputEntry, VersionID: &version},
		{ID: 5, Name: "switched off", URLPattern: "tldr.tech/tech/2026", Input: domain.InputPage},
	}
	page := mustURL(t, "https://tldr.tech/tech/2026-12-11")

	cases := []struct {
		source int64
		input  domain.ExpanderInput
		want   int64
	}{
		{source: 7, input: domain.InputPage, want: 3},
		{source: 8, input: domain.InputPage, want: 2},
		{source: 8, input: domain.InputEntry, want: 4},
	}
	for _, c := range cases {
		e, ok := MatchExpander(expanders, c.source, page, c.input)
		if !ok || e.ID != c.want {
			t.Errorf("source %d, %s: got %d (%v), want %d", c.source, c.input, e.ID, ok, c.want)
		}
	}
	if _, ok := MatchExpander(expanders, 8, mustURL(t, "https://other.example/"), domain.InputPage); ok {
		t.Error("an expander matches another site")
	}
}

func TestCheckLinks(t *testing.T) {
	page := mustURL(t, "https://tldr.tech/tech/2026-12-11")
	published := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	parent := domain.Item{ID: 42, PublishedAt: &published}
	links := []expand.Link{
		{URL: "https://news.example/a?utm_source=tldr", Title: " First\n story ", Teaser: "Teaser.", Section: "Big Tech", Keep: true},
		{URL: "https://sponsor.example/", Title: "Ad", Reason: "sponsor"},
		{URL: "https://news.example/a", Title: "Again", Keep: true},
		{URL: "/blog/post", Title: "Own blog", Keep: true},
		{URL: "https://blog.tldr.tech/post", Title: "Own subdomain", Keep: true},
		{URL: "javascript:alert(1)", Title: "Script", Keep: true},
		{URL: "https://tldr.tech/tech/2026-12-11#top", Title: "Itself", Keep: true},
		{URL: "https://other.example/b", Title: "Second", Keep: true},
	}

	kept, dropped := CheckLinks(page, parent, links, false)
	if len(kept) != 2 {
		t.Fatalf("kept = %+v, want 2", kept)
	}
	first := kept[0]
	if first.URL != "https://news.example/a?utm_source=tldr" || first.CanonicalURL != "https://news.example/a" ||
		first.Title != "First story" || first.Content != "Teaser." || first.Section != "Big Tech" ||
		first.Parent != 42 || first.Position != 1 || first.PublishedAt == nil || !first.PublishedAt.Equal(published) {
		t.Errorf("first = %+v", first)
	}
	if kept[1].URL != "https://other.example/b" || kept[1].Position != 2 {
		t.Errorf("second = %+v", kept[1])
	}

	reasons := map[string]string{}
	for _, d := range dropped {
		reasons[d.Title] = d.Reason
	}
	want := map[string]string{
		"Ad": "sponsor", "Again": ReasonRepeat, "Own blog": ReasonSameSite, "Own subdomain": ReasonSameSite,
		"Script": ReasonInvalid, "Itself": ReasonSelf,
	}
	for title, reason := range want {
		if reasons[title] != reason {
			t.Errorf("%q dropped for %q, want %q (all: %v)", title, reasons[title], reason, reasons)
		}
	}

	kept, _ = CheckLinks(page, parent, links, true)
	if len(kept) != 4 {
		t.Errorf("with same-site links allowed, kept %d, want 4", len(kept))
	}
}

func TestCheckLinksCutsWhatAScriptReturns(t *testing.T) {
	page := mustURL(t, "https://tldr.tech/tech/2026-12-11")
	long := strings.Repeat("ä", 5000)
	links := []expand.Link{
		{URL: "https://news.example/a", Title: long, Teaser: long, Section: long, Keep: true},
		{URL: "https://news.example/" + strings.Repeat("x", 3000), Title: "Long address", Keep: true},
		{URL: "https://ads.example/", Title: long, Teaser: long, Reason: long},
	}

	kept, dropped := CheckLinks(page, domain.Item{ID: 1}, links, false)
	if len(kept) != 1 || len(kept[0].Title) > 500 || len(kept[0].Section) > 200 || len(kept[0].Content) > domain.ExpandedLinkMaxTeaser ||
		!utf8.ValidString(kept[0].Title) {
		t.Errorf("kept = %d links, title %d bytes, section %d, teaser %d", len(kept), len(kept[0].Title), len(kept[0].Section), len(kept[0].Content))
	}
	if len(dropped) != 2 || dropped[0].Reason != ReasonInvalid || len(dropped[1].Reason) > 100 || dropped[1].Teaser != "" {
		t.Errorf("dropped = %d, want the long address invalid and the ad cut", len(dropped))
	}
}
