package ingest

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"

	"app/internal/domain"
)

// Entry is a feed entry, the start of an item.
type Entry struct {
	URL          string
	CanonicalURL string
	GUID         string
	Title        string
	Author       string
	ImageURL     string
	Language     string
	PublishedAt  *time.Time
	// Content is the entry's own text (content:encoded, else the
	// description), the fallback when the article page has none for us.
	Content string
	// Parent is the digest item a link of an expanded digest came from,
	// Section and Position where in the digest it stood (ADR 0012).
	Parent   int64
	Section  string
	Position int
}

// Feed is the result of fetching a source's feed.
type Feed struct {
	// NotModified is set when the server answered 304 to a conditional GET.
	NotModified  bool
	Kind         domain.SourceKind
	Title        string
	SiteURL      string
	Language     string
	ETag         string
	LastModified string
	Entries      []Entry
}

// FetchFeed fetches and parses a source's RSS or Atom feed with a conditional
// GET (ETag / Last-Modified).
func (c *Client) FetchFeed(ctx context.Context, src domain.Source) (Feed, error) {
	header := http.Header{}
	header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, */*;q=0.5")
	if src.ETag != "" {
		header.Set("If-None-Match", src.ETag)
	}
	if src.LastModified != "" {
		header.Set("If-Modified-Since", src.LastModified)
	}

	res, err := c.Get(ctx, src.URL, header, 0)
	if err != nil {
		return Feed{}, err
	}
	if res.StatusCode == http.StatusNotModified {
		return Feed{NotModified: true, ETag: src.ETag, LastModified: src.LastModified}, nil
	}

	return parseFeed(res)
}

// parseFeed reads a fetched RSS or Atom document.
func parseFeed(res *Response) (Feed, error) {
	parsed, err := gofeed.NewParser().Parse(bytes.NewReader(res.Body))
	if err != nil {
		return Feed{}, fmt.Errorf("parse feed: %w", err)
	}

	feed := Feed{
		Kind:         feedKind(parsed.FeedType),
		Title:        strings.TrimSpace(parsed.Title),
		SiteURL:      webURL(res.URL, parsed.Link),
		Language:     shortLanguage(parsed.Language),
		ETag:         res.Header.Get("ETag"),
		LastModified: res.Header.Get("Last-Modified"),
	}
	for _, item := range parsed.Items {
		if entry, ok := entryOf(item, res.URL, feed.Language); ok {
			feed.Entries = append(feed.Entries, entry)
		}
	}

	return feed, nil
}

func entryOf(item *gofeed.Item, base *url.URL, language string) (Entry, bool) {
	link := item.Link
	if link == "" && strings.HasPrefix(item.GUID, "http") {
		link = item.GUID
	}
	if strings.TrimSpace(link) == "" {
		return Entry{}, false
	}
	link = Resolve(base, link)
	canonical := Canonicalize(link)
	if canonical == "" {
		return Entry{}, false
	}

	entry := Entry{
		URL:          link,
		CanonicalURL: canonical,
		GUID:         strings.TrimSpace(item.GUID),
		Title:        strings.TrimSpace(item.Title),
		Language:     language,
		Content:      strings.TrimSpace(cmp.Or(item.Content, item.Description)),
	}

	if len(item.Authors) > 0 && item.Authors[0] != nil {
		entry.Author = strings.TrimSpace(item.Authors[0].Name)
	}

	switch {
	case item.PublishedParsed != nil:
		published := item.PublishedParsed.UTC()
		entry.PublishedAt = &published
	case item.UpdatedParsed != nil:
		updated := item.UpdatedParsed.UTC()
		entry.PublishedAt = &updated
	}

	if item.Image != nil {
		entry.ImageURL = webURL(base, item.Image.URL)
	}
	for _, enclosure := range item.Enclosures {
		if entry.ImageURL == "" && strings.HasPrefix(enclosure.Type, "image/") {
			entry.ImageURL = webURL(base, enclosure.URL)
		}
	}

	return entry, true
}

func feedKind(feedType string) domain.SourceKind {
	switch feedType {
	case "atom":
		return domain.KindAtom
	case "rss":
		return domain.KindRSS
	default:
		return ""
	}
}

// shortLanguage turns "de-DE" or "en_us" into "de" / "en".
func shortLanguage(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	primary, _, _ := strings.Cut(strings.ReplaceAll(tag, "_", "-"), "-")
	if len(primary) > 16 {
		return ""
	}

	return primary
}
