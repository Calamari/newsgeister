package ingest

import (
	"net/http"
	"net/url"
	"testing"
)

func TestTDMReservationsAreReadAsTDMRepSays(t *testing.T) {
	header := http.Header{}
	header.Set("TDM-Reservation", "1")
	header.Set("TDM-Policy", "javascript:alert(1)")
	if got := TDMFromHeader(header); !got.Reserved || got.Policy != "" {
		t.Errorf("header: %+v (a policy that isn't an http(s) link is dropped)", got)
	}
	header.Set("TDM-Reservation", "yes")
	if got := TDMFromHeader(header); got.Set {
		t.Errorf("an invalid value must leave the reservation unset: %+v", got)
	}

	page := []byte(`<html><head><meta name="TDM-Reservation" content="1"><meta name="tdm-policy" content="https://x.example/p"></head><body></body></html>`)
	if got := TDMFromHTML(page, "text/html"); !got.Reserved || got.Policy != "https://x.example/p" {
		t.Errorf("meta: %+v", got)
	}
	if got := TDMFromHTML([]byte(`<html><head></head><body><meta name="tdm-reservation" content="1"></body></html>`), ""); got.Set {
		t.Errorf("a tag in the body isn't the page's: %+v", got)
	}

	// Later techniques supersede earlier ones; an unset value doesn't reset.
	file := TDM{Reserved: true, Set: true}
	if got := file.override(TDM{}); !got.Reserved {
		t.Error("an absent header reset the file's reservation")
	}
	if got := file.override(TDM{Set: true}); got.Reserved {
		t.Error("a header saying 0 didn't supersede the file")
	}
}

func TestTDMFileRulesMatchLikeRobotsAndTheFirstWins(t *testing.T) {
	f, err := parseTDMFile([]byte(`[
		{"location": "/news/archive$", "tdm-reservation": 0},
		{"location": "/news/*.html", "tdm-reservation": 1, "tdm-policy": "https://rights.example/p.json"},
		{"location": "/news/", "tdm-reservation": "0"},
		{"location": "no-slash", "tdm-reservation": 1}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]TDM{
		"https://a.example/news/archive":          {Set: true},
		"https://a.example/news/archive/old.html": {Reserved: true, Policy: "https://rights.example/p.json", Set: true},
		"https://a.example/news/2026/x.html":      {Reserved: true, Policy: "https://rights.example/p.json", Set: true},
		"https://a.example/news/2026/x":           {Set: true},
		"https://a.example/sport/x.html":          {},
	}
	for raw, want := range cases {
		u, _ := url.Parse(raw)
		if got := f.match(u); got != want {
			t.Errorf("%s: %+v, want %+v", raw, got, want)
		}
	}
	if _, err := parseTDMFile([]byte(`{"location": "/"}`)); err == nil {
		t.Error("a file that isn't an array was accepted")
	}
}
