// Package expanders adapts internal/ingest/expand to the admin screens
// and the assistant: it finds an expander's stored digest pages, runs a
// script on one without writing anything (a dry run), and fetches a page
// an admin names (ADR 0012).
package expanders

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"go.laravel.com/date"

	"app/internal/domain"
	"app/internal/ingest"
	"app/internal/ingest/expand"
	"app/internal/store"
	"app/services"
)

// Pages are the stored digest pages an expander applies to: the latest
// limit items of its sources (of digest sources when it has none) within
// the raw HTML's retention whose address its pattern matches. failedOnly
// keeps the failed ones, for running them again.
func Pages(ctx context.Context, e store.ExpanderSummary, failedOnly bool, limit int) ([]store.StoredPage, error) {
	pattern, err := ingest.ExpanderPattern(e.URLPattern)
	if err != nil {
		return nil, err
	}
	since := date.Now(ctx).Add(-services.From(ctx).RawHTML.Retention)
	// The pattern is matched here, so read more than limit candidates.
	candidates, err := services.From(ctx).Store.DigestPages(ctx, e.SourceIDs, since, failedOnly, min(max(limit*10, 500), 5000))
	if err != nil {
		return nil, err
	}

	pages := []store.StoredPage{}
	for _, page := range candidates {
		if e.Input == string(domain.InputPage) && page.FetchedAt == nil {
			continue
		}
		if e.Input == string(domain.InputEntry) && page.FeedContent == "" {
			continue
		}
		u, err := url.Parse(pageAddress(page, e.Input))
		if err != nil || !pattern.MatchString(ingest.PatternTarget(u)) {
			continue
		}
		pages = append(pages, page)
		if len(pages) == limit {
			break
		}
	}

	return pages, nil
}

// pageAddress is the address the pipeline gives a script: the fetched
// page's own after redirects, or the feed entry's link for an expander that
// reads the entry.
func pageAddress(page store.StoredPage, input string) string {
	if page.FetchedURL != "" && input != string(domain.InputEntry) {
		return page.FetchedURL
	}

	return page.URL
}

// DryLink is a link of a dry run.
type DryLink struct {
	URL     string `json:"url"`
	Title   string `json:"title"`
	Teaser  string `json:"teaser,omitempty"`
	Section string `json:"section,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Known is a link the source already has an item for: running the
	// script for real wouldn't add it again.
	Known bool `json:"known,omitempty"`
}

// DryRun is what a script made of one page, without writing anything.
type DryRun struct {
	VersionID  int64     `json:"versionId,omitempty"`
	ItemID     int64     `json:"itemId,omitempty"`
	URL        string    `json:"url"`
	Title      string    `json:"title"`
	Kept       []DryLink `json:"kept"`
	Dropped    []DryLink `json:"dropped"`
	Steps      uint64    `json:"steps"`
	DurationMS int64     `json:"durationMs"`
	Output     []string  `json:"output"`
	Error      string    `json:"error,omitempty"`
}

// Page is a digest page ready for a script.
type Page struct {
	ItemID   int64
	SourceID int64
	Title    string
	Item     domain.Item
	Input    expand.Page
}

// ErrPageGone is a stored page whose raw HTML was pruned.
var ErrPageGone = errors.New("this page is no longer stored")

// ErrReserved is a page whose rightsholder reserves text and data mining:
// it isn't stored, and no model may read it.
var ErrReserved = errors.New("this page reserves text and data mining")

// ErrNotHTML is an address that doesn't answer with a web page.
var ErrNotHTML = errors.New("this address isn't a web page")

// Load reads a stored digest page for a script of the given input.
func Load(ctx context.Context, page store.StoredPage, input string) (Page, error) {
	if page.TDMReserved {
		return Page{}, ErrReserved
	}
	address, err := url.Parse(pageAddress(page, input))
	if err != nil {
		return Page{}, err
	}
	item := domain.Item{ID: page.ItemID, SourceID: page.SourceID, CreatedAt: page.CreatedAt}
	loaded := Page{ItemID: page.ItemID, SourceID: page.SourceID, Title: page.Title, Item: item}
	if input == string(domain.InputEntry) {
		loaded.Input = expand.Page{URL: address, HTML: []byte(page.FeedContent), ContentType: "text/html; charset=utf-8"}
		return loaded, nil
	}
	if page.FetchedAt == nil {
		return Page{}, ErrPageGone
	}
	body, err := services.From(ctx).Processor.Raw.Get(ctx, ingest.RawKey(page.ItemID, *page.FetchedAt))
	if err != nil {
		return Page{}, fmt.Errorf("%w: %w", ErrPageGone, err)
	}
	// Stored before reservations were looked for: the page's own still
	// counts.
	if ingest.TDMFromHTML(body, page.ContentType).Reserved {
		return Page{}, ErrReserved
	}
	loaded.Input = expand.Page{URL: address, HTML: body, ContentType: page.ContentType}

	return loaded, nil
}

// Fetch fetches a page an admin names, once, through the article client:
// robots.txt, the host's turn and the address checks apply; a page that
// reserves text and data mining is refused.
func Fetch(ctx context.Context, rawURL string) (Page, error) {
	client := services.From(ctx).Processor.Client
	tdm, err := client.TDMFile(ctx, rawURL, 10*time.Second)
	if err != nil && !ingest.IsPermanent(err) {
		return Page{}, err
	}
	if tdm.Reserved {
		return Page{}, ErrReserved
	}
	header := http.Header{}
	header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")
	res, err := client.Get(ctx, rawURL, header, 10*time.Second)
	if err != nil {
		return Page{}, err
	}
	if requested, err := url.Parse(rawURL); err == nil && (res.URL.Scheme != requested.Scheme || res.URL.Host != requested.Host) {
		// Redirected to another site: its file applies.
		if tdm, err = client.TDMFile(ctx, res.URL.String(), 10*time.Second); err != nil && !ingest.IsPermanent(err) {
			return Page{}, err
		}
		if tdm.Reserved {
			return Page{}, ErrReserved
		}
	}
	contentType := res.Header.Get("Content-Type")
	if !ingest.IsHTML(contentType) {
		return Page{}, ErrNotHTML
	}
	if ingest.TDMFromHeader(res.Header).Override(ingest.TDMFromHTML(res.Body, contentType)).Reserved {
		return Page{}, ErrReserved
	}

	return Page{
		Item:  domain.Item{CreatedAt: date.Now(ctx)},
		Input: expand.Page{URL: res.URL, HTML: res.Body, ContentType: contentType},
	}, nil
}

// Try runs script on page as the pipeline would, without writing: the
// pipeline's own checks apply, and links the source already has are
// marked.
func Try(ctx context.Context, script string, allowSameSite bool, page Page) DryRun {
	run := DryRun{ItemID: page.ItemID, URL: page.Input.URL.String(), Title: page.Title, Kept: []DryLink{}, Dropped: []DryLink{}}
	result, err := expand.Run(ctx, script, page.Input, services.From(ctx).Processor.ExpandLimits)
	run.Steps, run.DurationMS, run.Output = result.Steps, result.Duration.Milliseconds(), result.Output
	if run.Output == nil {
		run.Output = []string{}
	}
	if err != nil {
		run.Error = ingest.ErrorMessage(err)
		return run
	}

	kept, dropped := ingest.CheckLinks(page.Input.URL, page.Item, result.Links, allowSameSite)
	var canonical []string
	for _, entry := range kept {
		canonical = append(canonical, entry.CanonicalURL)
	}
	known := map[string]bool{}
	if page.SourceID != 0 {
		known, err = services.From(ctx).Store.KnownURLs(ctx, page.SourceID, canonical)
		if err != nil {
			run.Error = err.Error()
		}
	}
	for _, entry := range kept {
		run.Kept = append(run.Kept, DryLink{URL: entry.URL, Title: entry.Title, Teaser: entry.Content, Section: entry.Section, Known: known[entry.CanonicalURL]})
	}
	for _, link := range dropped {
		run.Dropped = append(run.Dropped, DryLink{URL: link.URL, Title: link.Title, Reason: link.Reason})
	}

	return run
}
