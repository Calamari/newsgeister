package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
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
	if got := file.Override(TDM{}); !got.Reserved {
		t.Error("an absent header reset the file's reservation")
	}
	if got := file.Override(TDM{Set: true}); got.Reserved {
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

// A tdmrep.json that answers with a server error is unknown, not "no
// reservation": the caller gets ErrTDMUnknown, kept for a short while so
// the site isn't asked again for every item, and reads the file once the
// site answers.
func TestAServerErrorLeavesTheTDMFileUnknown(t *testing.T) {
	var hits atomic.Int32
	failing := atomic.Bool{}
	failing.Store(true)
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/tdmrep.json" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		if failing.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"location": "/", "tdm-reservation": 1}]`))
	})
	c := testClient()
	ctx := context.Background()
	for range 3 {
		if _, err := c.TDMFile(ctx, server.URL+"/a", 0); !errors.Is(err, ErrTDMUnknown) || IsPermanent(err) {
			t.Fatalf("a 503: %v, want ErrTDMUnknown, to retry", err)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("the file was fetched %d times while unknown, want once", n)
	}
	// After tdmUnknownFor it is fetched again.
	failing.Store(false)
	c.tdm.mu.Lock()
	for origin, e := range c.tdm.entries {
		e.expires = time.Now().Add(-time.Second)
		c.tdm.entries[origin] = e
	}
	c.tdm.mu.Unlock()
	got, err := c.TDMFile(ctx, server.URL+"/a", 0)
	if err != nil || !got.Reserved {
		t.Errorf("once the site answers: %+v, %v", got, err)
	}

	// A timeout is unknown too.
	slow := serve(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) })
	quick := testClient()
	quick.cfg.Timeout = 50 * time.Millisecond
	if _, err := NewClient(quick.cfg, nil).TDMFile(ctx, slow.URL+"/a", 0); !errors.Is(err, ErrTDMUnknown) {
		t.Errorf("a timeout: %v, want ErrTDMUnknown", err)
	}
}
