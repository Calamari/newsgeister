package ingest

import (
	"bytes"
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"code.dny.dev/ssrf"
	"golang.org/x/net/html"
)

// ErrNoFeed means an address is neither a feed nor a page that leads to one.
var ErrNoFeed = errors.New("no feed found")

// FeedOption is one feed found for an address.
type FeedOption struct {
	Feed
	URL string
	// StoriesPerWeek estimates the feed's volume from its entries' dates;
	// nil when the entries carry none.
	StoriesPerWeek *int
}

// maxFeedOptions caps the section feeds offered for one page. A discovery
// fetches at most maxCandidates feed addresses, on the page's own host and
// at most maxOtherHosts others, so a page can't make us fan out.
const (
	maxFeedOptions = 6
	maxCandidates  = 10
	maxOtherHosts  = 2
)

// commonFeedPaths are tried on the site's root when a page links no feed.
var commonFeedPaths = []string{"/feed", "/rss", "/feed.xml", "/rss.xml", "/atom.xml", "/index.xml"}

const feedAccept = "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.8, text/html;q=0.7, */*;q=0.5"

// Discover finds the feeds for an address: the address itself when it is a
// feed, else the feeds the page names in <link rel="alternate">, else the
// first common feed path on its site that answers with a feed. Every request
// goes through Get, with its SSRF guard, robots.txt and host delay.
func (c *Client) Discover(ctx context.Context, rawURL string, now time.Time) ([]FeedOption, error) {
	header := http.Header{}
	header.Set("Accept", feedAccept)

	res, err := c.Get(ctx, rawURL, header, 0)
	if err != nil {
		return nil, err
	}
	if feed, err := parseFeed(res); err == nil {
		return []FeedOption{newFeedOption(res.URL.String(), feed, now)}, nil
	}

	candidates := limitCandidates(res.URL, alternateFeeds(res.URL, res.Body))
	stopAtFirst := false
	if len(candidates) == 0 {
		stopAtFirst = true
		for _, path := range commonFeedPaths {
			candidates = append(candidates, res.URL.ResolveReference(&url.URL{Path: path}).String())
		}
	}

	var options []FeedOption
	var lastErr error
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		res, err := c.Get(ctx, candidate, header, 0)
		if err != nil {
			lastErr = err
			continue
		}
		feed, err := parseFeed(res)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(options, func(o FeedOption) bool { return o.URL == res.URL.String() }) {
			continue
		}
		options = append(options, newFeedOption(res.URL.String(), feed, now))
		if stopAtFirst || len(options) == maxFeedOptions {
			break
		}
	}
	if len(options) == 0 {
		if lastErr != nil && !isHTTPStatus(lastErr) {
			return nil, lastErr
		}
		return nil, ErrNoFeed
	}

	return options, nil
}

// limitCandidates keeps, in order, the first maxCandidates feed addresses
// on the page's host or on one of the first maxOtherHosts other hosts.
func limitCandidates(page *url.URL, candidates []string) []string {
	var kept, others []string
	for _, candidate := range candidates {
		u, err := url.Parse(candidate)
		if err != nil {
			continue
		}
		host := strings.ToLower(u.Host)
		if host != strings.ToLower(page.Host) && !slices.Contains(others, host) {
			if len(others) == maxOtherHosts {
				continue
			}
			others = append(others, host)
		}
		kept = append(kept, candidate)
		if len(kept) == maxCandidates {
			break
		}
	}

	return kept
}

func isHTTPStatus(err error) bool {
	var status *HTTPError

	return errors.As(err, &status)
}

func newFeedOption(feedURL string, feed Feed, now time.Time) FeedOption {
	slices.SortStableFunc(feed.Entries, func(a, b Entry) int {
		switch {
		case a.PublishedAt == nil && b.PublishedAt == nil:
			return 0
		case a.PublishedAt == nil:
			return 1
		case b.PublishedAt == nil:
			return -1
		}
		return b.PublishedAt.Compare(*a.PublishedAt)
	})

	return FeedOption{Feed: feed, URL: feedURL, StoriesPerWeek: storiesPerWeek(feed.Entries, now)}
}

// storiesPerWeek counts the entries of the last week. A feed that holds less
// than a week of entries is extrapolated from the time they span.
func storiesPerWeek(entries []Entry, now time.Time) *int {
	const week = 7 * 24 * time.Hour
	var dated []time.Time
	for _, e := range entries {
		if e.PublishedAt != nil && !e.PublishedAt.After(now) {
			dated = append(dated, *e.PublishedAt)
		}
	}
	if len(dated) == 0 {
		return nil
	}

	oldest := slices.MinFunc(dated, time.Time.Compare)
	span := now.Sub(oldest)
	if span < week && span >= time.Hour && len(dated) > 1 {
		// n entries mark n-1 gaps.
		n := int(math.Round(float64(len(dated)-1) * float64(week) / float64(span)))

		return &n
	}

	n := 0
	for _, d := range dated {
		if now.Sub(d) < week {
			n++
		}
	}

	return &n
}

// alternateFeeds returns the RSS and Atom feeds an HTML page links in its
// head, resolved against base, in page order.
func alternateFeeds(base *url.URL, body []byte) []string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}

	var feeds []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "link" {
			var rel, typ, href string
			for _, a := range n.Attr {
				switch strings.ToLower(a.Key) {
				case "rel":
					rel = strings.ToLower(a.Val)
				case "type":
					typ = strings.ToLower(strings.TrimSpace(a.Val))
				case "href":
					href = a.Val
				}
			}
			isFeed := typ == "application/rss+xml" || typ == "application/atom+xml"
			if slices.Contains(strings.Fields(rel), "alternate") && isFeed {
				if link := webURL(base, href); link != "" && !slices.Contains(feeds, link) {
					feeds = append(feeds, link)
				}
			}
		}
		if n.Type == html.ElementNode && n.Data == "body" {
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)

	return feeds
}

// IsProhibitedAddress reports whether err is the SSRF guard refusing a
// private, local or otherwise non-public address.
func IsProhibitedAddress(err error) bool {
	return errors.Is(err, ssrf.ErrProhibitedIP) || errors.Is(err, ssrf.ErrProhibitedNetwork) ||
		errors.Is(err, ssrf.ErrProhibitedPort) || errors.Is(err, ssrf.ErrInvalidHostPort)
}
