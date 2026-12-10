package ingest

import (
	"net/url"
	"strings"
	"testing"
)

func BenchmarkExtract(b *testing.B) {
	page := []byte(`<!doctype html><html lang="en"><head><title>Night buses</title></head><body>` +
		strings.Repeat(`<nav><a href="/a">Section</a></nav><div class="teaser"><a href="/t">Teaser</a></div>`, 50) +
		`<article><h1>Night buses</h1>` + strings.Repeat("<p>"+report+"</p>", 3) + `</article></body></html>`)
	pageURL, _ := url.Parse("https://stadtbote.example/a")
	b.SetBytes(int64(len(page)))

	for b.Loop() {
		if _, err := Extract(page, "text/html", pageURL); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSimhash(b *testing.B) {
	text := strings.Repeat(report+" ", 3)
	b.SetBytes(int64(len(text)))

	for b.Loop() {
		Simhash(text)
	}
}
