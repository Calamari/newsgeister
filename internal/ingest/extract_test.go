package ingest

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestExtractKeepsTheArticleAndDropsThePage(t *testing.T) {
	page := `<!doctype html><html lang="de-DE"><head><title>Night buses | Stadtbote</title>
<link rel="canonical" href="/2026/night-buses">
<meta property="og:image" content="https://stadtbote.example/bus.jpg"></head>
<body><nav><a href="/">Home</a> <a href="/sport">Sport</a></nav>
<article><h1>Night buses are coming</h1>` + strings.Repeat(`<p>`+report+`</p>`, 2) + `
<script>track()</script><p><a href="https://council.example/minutes" onclick="x()">Minutes</a></p></article>
<footer>Imprint · Privacy</footer></body></html>`
	pageURL, _ := url.Parse("https://stadtbote.example/2026/night-buses?utm_source=rss")

	got, err := Extract([]byte(page), "text/html; charset=utf-8", pageURL)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(got.Text, "night bus network") || strings.Contains(got.Text, "Imprint") {
		t.Errorf("text = %q", got.Text)
	}
	if strings.Contains(got.HTML, "<script") || strings.Contains(got.HTML, "onclick") || !strings.Contains(got.HTML, `rel="nofollow`) {
		t.Errorf("html = %q", got.HTML)
	}
	if got.CanonicalURL != "https://stadtbote.example/2026/night-buses" || got.Language != "de" {
		t.Errorf("canonical %q, language %q", got.CanonicalURL, got.Language)
	}
	if got.Words < 150 {
		t.Errorf("words = %d", got.Words)
	}
	if got.ImageURL != "https://stadtbote.example/bus.jpg" {
		t.Errorf("image = %q", got.ImageURL)
	}
}

func TestExtractDecodesLegacyCharsets(t *testing.T) {
	page := "<html><head><meta charset=\"iso-8859-1\"></head><body><article><p>" +
		strings.Repeat("Gr\xfc\xdfe aus M\xfcnchen und dem sch\xf6nen S\xfcden. ", 30) + "</p></article></body></html>"
	pageURL, _ := url.Parse("https://zeitung.example/a")

	got, err := Extract([]byte(page), "text/html", pageURL)
	if err == nil && got.ImageURL != "" {
		t.Errorf("image = %q for a page without one", got.ImageURL)
	}
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(got.Text, "Grüße aus München") {
		t.Errorf("text = %q", got.Text[:min(len(got.Text), 80)])
	}
}

func TestExtractFailsWithoutContent(t *testing.T) {
	pageURL, _ := url.Parse("https://zeitung.example/a")

	if _, err := Extract([]byte("<html><body></body></html>"), "text/html", pageURL); err == nil {
		t.Error("an empty page extracted without error")
	}
}

func TestExtractRefusesPagesWithoutArticleText(t *testing.T) {
	page := `<html><head><title>Live</title></head><body><nav>` + strings.Repeat(`<a href="/x">Section</a> `, 80) +
		`</nav><div class="player">Video</div><p>Watch the evening news live.</p></body></html>`
	pageURL, _ := url.Parse("https://zeitung.example/live")

	if _, err := Extract([]byte(page), "text/html", pageURL); !errors.Is(err, ErrNotArticle) {
		t.Errorf("err = %v, want ErrNotArticle", err)
	}
}
