package expand

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func digestPage(t *testing.T) Page {
	t.Helper()
	body, err := os.ReadFile("testdata/digest.html")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://digest.example/tech/2026-12-11")

	return Page{URL: u, HTML: body, ContentType: "text/html; charset=utf-8"}
}

func TestExampleKeepsArticlesAndDropsSponsors(t *testing.T) {
	result, err := Run(context.Background(), Example, digestPage(t), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}

	want := []Link{
		{URL: "https://sponsor.example/product?utm_source=digest", Title: "Build models faster (Sponsor)", Reason: "sponsor"},
		{URL: "https://news.example/2026/12/10/chips?accessToken=abc&utm_source=digest", Title: "Chip maker keeps ownership of its servers", Teaser: "The company will keep owning the computers it supplies to cloud providers abroad.", Section: "Big Tech & Startups", Keep: true},
		{URL: "https://devices.example/alexa", Title: "Retailer plans mobile devices for its agent", Teaser: "New devices are planned from 2027.", Section: "Big Tech & Startups", Keep: true},
		{URL: "https://launchpad.example/apply", Title: "Apply to join the partner launchpad (Sponsor)", Reason: "sponsor"},
		{URL: "https://digest.example/blog/visualizing-code", Title: "Visualizing code helps a lot", Teaser: "Diagrams of a codebase.", Section: "Programming, Design & Data Science", Keep: true},
	}
	if len(result.Links) != len(want) {
		t.Fatalf("links = %+v, want %d", result.Links, len(want))
	}
	for i := range want {
		if result.Links[i] != want[i] {
			t.Errorf("link %d = %+v, want %+v", i, result.Links[i], want[i])
		}
	}
	if result.Steps == 0 {
		t.Error("steps aren't counted")
	}
}

func TestPageAPI(t *testing.T) {
	script := `
def expand(page):
    print(page.url, page.title)
    first = page.select_one("article a")
    print(first.tag, first.parent.tag, first.attr("class"), first.attr("missing"))
    print(re.find(r"(\d+) minute", "Chips (7 minute read)"), re.search("^Build", first.text), re.find("nothing", "x"))
    print(len(page.select("article")), page.select_one("table"))
    return [keep(first.attr("href"))]
`
	result, err := Run(context.Background(), script, digestPage(t), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"https://digest.example/tech/2026-12-11 Daily Digest 2026-12-11",
		"a article None None",
		"7 True None",
		"5 None",
	}
	if strings.Join(result.Output, "\n") != strings.Join(want, "\n") {
		t.Errorf("output = %q, want %q", result.Output, want)
	}
}

func TestScriptErrors(t *testing.T) {
	cases := map[string]struct {
		script string
		limits func(*Limits)
		want   string
	}{
		"syntax":         {script: "def expand(page) return []", want: "expander.star:1"},
		"no expand":      {script: "x = 1", want: "must define expand(page)"},
		"runtime":        {script: "def expand(page):\n    return page.missing.x", want: "has no .missing"},
		"wrong return":   {script: "def expand(page):\n    return None", want: "must return a list"},
		"wrong element":  {script: "def expand(page):\n    return ['https://a.example/']", want: "returned a string"},
		"no load":        {script: "load('x.star', 'y')\ndef expand(page):\n    return []", want: "load is not available"},
		"bad selector":   {script: "def expand(page):\n    return page.select('[[')", want: "not a CSS selector"},
		"bad pattern":    {script: "def expand(page):\n    return re.search('(', '')", want: "re.search"},
		"drop no reason": {script: "def expand(page):\n    return [drop('https://a.example/', '')]", want: "give a reason"},
		"steps": {
			script: "def expand(page):\n    n = 0\n    while True:\n        n += 1\n    return []",
			limits: func(l *Limits) { l.MaxSteps = 10_000 },
			want:   "more than 10000 steps",
		},
		"timeout": {
			script: "def expand(page):\n    n = 0\n    while True:\n        n += 1\n    return []",
			limits: func(l *Limits) { l.MaxSteps = 1 << 62; l.Timeout = 50 * time.Millisecond },
			want:   "took longer than 50ms",
		},
		"too many links": {
			script: "def expand(page):\n    return [keep('https://a.example/%d' % i) for i in range(5)]",
			limits: func(l *Limits) { l.MaxLinks = 3 },
			want:   "returned 5 links, more than the 3 allowed",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			limits := DefaultLimits()
			if c.limits != nil {
				c.limits(&limits)
			}
			_, err := Run(context.Background(), c.script, digestPage(t), limits)
			var scriptErr *Error
			if !errors.As(err, &scriptErr) {
				t.Fatalf("err = %v, want a script error", err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %q, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	if err := Check(Example); err != nil {
		t.Errorf("Check(Example) = %v", err)
	}
	if err := Check("def expand(page) return []"); err == nil {
		t.Error("Check accepts a syntax error")
	}
	if err := Check("x = 1"); err == nil {
		t.Error("Check accepts a script without expand")
	}
}

func TestTrimHTMLKeepsStructureAndLinks(t *testing.T) {
	page := []byte(`<html><head><title>T</title><style>p{}</style></head><body>
<script>alert(1)</script><!-- note -->
<section class="s" data-x="1" style="color:red"><h3>Big Tech</h3>
<article><a href="https://a.example/" onclick="x()"><h3>Title</h3></a><div class="newsletter-html">` + strings.Repeat("word ", 100) + `</div></article>
<img src="x.png"></section></body></html>`)

	got := TrimHTML(page, "text/html", 40, 10_000)
	for _, want := range []string{`<section class="s">`, `<a href="https://a.example/"><h3>Title</h3></a>`, `<div class="newsletter-html">word word`, "…</div>"} {
		if !strings.Contains(got, want) {
			t.Errorf("trimmed page lacks %q:\n%s", want, got)
		}
	}
	for _, gone := range []string{"alert", "note", "style", "data-x", "onclick", "img", "<title>"} {
		if strings.Contains(got, gone) {
			t.Errorf("trimmed page keeps %q:\n%s", gone, got)
		}
	}
	if short := TrimHTML(page, "text/html", 40, 50); !strings.HasSuffix(short, "<!-- cut here: the page goes on -->") {
		t.Errorf("a long page isn't cut: %q", short)
	}
}
