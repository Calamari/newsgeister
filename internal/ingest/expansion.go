package ingest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"app/internal/domain"
	"app/internal/ingest/expand"
)

// ErrNoExpander fails an entry of a digest source that no expander
// matches: shown as one item, a whole newsletter would be scored as one
// story.
var ErrNoExpander = errors.New("no expander matches this digest page")

// ErrDigestReserved fails an entry of a digest source whose page reserves
// text and data mining: no script reads it, and it isn't an article.
var ErrDigestReserved = errors.New("this digest page reserves text and data mining, so it isn't expanded")

// ErrExpanderKeptNothing fails a digest item whose expander kept no link;
// the page's layout has probably changed.
var ErrExpanderKeptNothing = errors.New("the expander kept no link")

// ExpanderSet is what a source's items are expanded with: the switched-on
// expanders that may apply to it, and whether it is a digest.
type ExpanderSet struct {
	Digest    bool
	Expanders []domain.Expander
}

// Expansion is one run of an expander on a digest item.
type Expansion struct {
	ItemID     int64
	ExpanderID int64
	VersionID  *int64
	Outcome    domain.ExpansionOutcome
	Kept       int
	NewItems   int
	Dropped    []expand.Link
	Error      string
	Steps      uint64
	Duration   time.Duration
	At         time.Time
}

// ExpanderPattern compiles an expander's URL pattern. It is matched against
// a page's host, path and query ("tldr.tech/tech/2026-12-11") from the
// start, like a robots.txt rule: * stands for any characters, a final $
// anchors the end. A scheme in front ("https://") is ignored.
func ExpanderPattern(pattern string) (*regexp.Regexp, error) {
	pattern = strings.TrimSpace(pattern)
	pattern = strings.TrimPrefix(strings.TrimPrefix(pattern, "https://"), "http://")
	if pattern == "" || strings.HasPrefix(pattern, "/") || strings.HasPrefix(pattern, "*") {
		return nil, errors.New("a pattern starts with the site's host, such as tldr.tech/tech/")
	}
	anchored := strings.HasSuffix(pattern, "$")
	pattern = strings.TrimSuffix(pattern, "$")
	if host, rest, found := strings.Cut(pattern, "/"); found {
		pattern = strings.ToLower(host) + "/" + rest
	} else {
		pattern = strings.ToLower(pattern)
	}
	parts := strings.Split(pattern, "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	expr := "^" + strings.Join(parts, ".*")
	if anchored {
		expr += "$"
	}

	return regexp.Compile(expr)
}

// PatternTarget is what an expander pattern is matched against.
func PatternTarget(u *url.URL) string {
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}

	return strings.ToLower(u.Hostname()) + path
}

// MatchExpander picks the expander of input kind for a page of source at u:
// one limited to the source before one for every source, then the longest
// pattern, then the oldest.
func MatchExpander(expanders []domain.Expander, sourceID int64, u *url.URL, input domain.ExpanderInput) (domain.Expander, bool) {
	if u == nil {
		return domain.Expander{}, false
	}
	target := PatternTarget(u)
	var matches []domain.Expander
	for _, e := range expanders {
		if e.Input != input || e.VersionID == nil {
			continue
		}
		if len(e.SourceIDs) > 0 && !slices.Contains(e.SourceIDs, sourceID) {
			continue
		}
		pattern, err := ExpanderPattern(e.URLPattern)
		if err != nil || !pattern.MatchString(target) {
			continue
		}
		matches = append(matches, e)
	}
	if len(matches) == 0 {
		return domain.Expander{}, false
	}
	slices.SortStableFunc(matches, moreSpecific)

	return matches[0], true
}

func moreSpecific(a, b domain.Expander) int {
	limitedA, limitedB := len(a.SourceIDs) > 0, len(b.SourceIDs) > 0
	if limitedA != limitedB {
		if limitedA {
			return -1
		}
		return 1
	}

	return cmp.Or(-cmp.Compare(len(a.URLPattern), len(b.URLPattern)), cmp.Compare(a.ID, b.ID))
}

// Dropped reasons the pipeline adds to a script's own.
const (
	ReasonInvalid  = "invalid"
	ReasonSameSite = "same-site"
	ReasonRepeat   = "repeat"
	ReasonSelf     = "self"
	ReasonTooMany  = "too many"
)

// CheckLinks turns what a script returned into entries for the links to
// keep, and the dropped links with their reasons. It is the pipeline's own
// filter, applied whatever the script did: a link must be an http(s) URL
// that isn't the page itself, appear once, and (unless the expander allows
// it) lead off the digest's own site; at most domain.MaxExpandedLinks are
// kept.
func CheckLinks(page *url.URL, parent domain.Item, links []expand.Link, allowSameSite bool) ([]Entry, []expand.Link) {
	self := ""
	if page != nil {
		self = Canonicalize(page.String())
	}
	published := parent.PublishedAt
	if published == nil && !parent.CreatedAt.IsZero() {
		created := parent.CreatedAt
		published = &created
	}

	var kept []Entry
	var dropped []expand.Link
	seen := map[string]bool{}
	for _, link := range links {
		link.URL = webURL(page, link.URL)
		if len(link.URL) > maxLinkURL {
			link.URL = ""
		}
		link.Title = cut(oneLine(link.Title), maxLinkTitle)
		link.Section = cut(oneLine(link.Section), maxLinkSection)
		link.Reason = cut(oneLine(link.Reason), maxLinkReason)
		if !link.Keep {
			link.Teaser = ""
			dropped = append(dropped, link)
			continue
		}
		canonical := Canonicalize(link.URL)
		reason := ""
		switch {
		case link.URL == "" || canonical == "":
			reason = ReasonInvalid
		case canonical == self:
			reason = ReasonSelf
		case seen[canonical]:
			reason = ReasonRepeat
		case !allowSameSite && sameSite(page, link.URL):
			reason = ReasonSameSite
		case len(kept) >= domain.MaxExpandedLinks:
			reason = ReasonTooMany
		}
		if reason != "" {
			dropped = append(dropped, expand.Link{URL: link.URL, Title: link.Title, Reason: reason})
			continue
		}
		seen[canonical] = true
		kept = append(kept, Entry{
			URL:          link.URL,
			CanonicalURL: canonical,
			Title:        link.Title,
			PublishedAt:  published,
			Content:      teaser(link.Teaser),
			Parent:       parent.ID,
			Section:      link.Section,
			Position:     len(kept) + 1,
		})
	}

	return kept, dropped
}

// oneLine is s as a single line, its runs of whitespace collapsed.
func oneLine(s string) string {
	return strings.Join(strings.Fields(domain.CleanLine(s)), " ")
}

// The longest texts of a link that are stored; a script could return
// strings of any length.
const (
	maxLinkURL     = 2000
	maxLinkTitle   = 500
	maxLinkSection = 200
	maxLinkReason  = 100
)

func teaser(s string) string {
	return cut(strings.TrimSpace(s), domain.ExpandedLinkMaxTeaser)
}

// cut is s in at most n bytes, without a broken character at the end.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}

	return strings.ToValidUTF8(s[:n], "")
}

// sameSite reports whether link is on the digest's own site (its
// registrable domain: tldr.tech also covers www.tldr.tech and
// blog.tldr.tech).
func sameSite(page *url.URL, link string) bool {
	if page == nil {
		return false
	}
	u, err := url.Parse(link)
	if err != nil {
		return false
	}

	return registrable(page.Hostname()) == registrable(u.Hostname())
}

func registrable(host string) string {
	host = strings.ToLower(host)
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}

	return host
}

// digestEntry reports whether item is an entry of a digest source: a list
// of links, never an article of its own. The articles it became are not.
func (p *Processor) digestEntry(ctx context.Context, item domain.Item) (bool, error) {
	if item.ParentItemID != nil {
		return false, nil
	}
	set, err := p.Store.ExpandersFor(ctx, item.SourceID)

	return set.Digest, err
}

// expandEntry expands a discovered item with an expander that reads the
// feed entry's own content, before any page is fetched. It reports whether
// the item was handled.
func (p *Processor) expandEntry(ctx context.Context, item domain.Item) (bool, error) {
	if item.ParentItemID != nil || strings.TrimSpace(item.FeedContent) == "" {
		return false, nil
	}
	set, err := p.Store.ExpandersFor(ctx, item.SourceID)
	if err != nil || len(set.Expanders) == 0 {
		return false, err
	}
	u, err := url.Parse(item.URL)
	if err != nil {
		return false, nil
	}
	e, ok := MatchExpander(set.Expanders, item.SourceID, u, domain.InputEntry)
	if !ok {
		return false, nil
	}

	return true, p.runExpander(ctx, item, e, expand.Page{URL: u, HTML: []byte(item.FeedContent), ContentType: "text/html; charset=utf-8"})
}

// expandPage expands a fetched item whose page an expander matches. An
// item of a digest source that none matches fails. It reports whether the
// item was handled.
func (p *Processor) expandPage(ctx context.Context, item domain.Item, page *Response) (bool, error) {
	if item.ParentItemID != nil {
		return false, nil
	}
	set, err := p.Store.ExpandersFor(ctx, item.SourceID)
	if err != nil {
		return false, err
	}
	if len(set.Expanders) == 0 && !set.Digest {
		return false, nil
	}
	e, ok := MatchExpander(set.Expanders, item.SourceID, page.URL, domain.InputPage)
	if !ok {
		if set.Digest {
			return true, Permanent(ErrNoExpander)
		}
		return false, nil
	}

	return true, p.runExpander(ctx, item, e, expand.Page{URL: page.URL, HTML: page.Body, ContentType: page.Header.Get("Content-Type")})
}

// runExpander runs e on the digest item's page. The kept links become
// discovered items of the same source, queued in the transaction that
// moves the digest item to expanded. A script failure or a run that keeps
// nothing fails the item (it can run again once the script is fixed: its
// raw HTML is kept).
func (p *Processor) runExpander(ctx context.Context, item domain.Item, e domain.Expander, page expand.Page) error {
	run := Expansion{ItemID: item.ID, ExpanderID: e.ID, VersionID: e.VersionID, At: p.Now(ctx)}
	result, err := expand.Run(ctx, e.Script, page, p.ExpandLimits)
	run.Steps, run.Duration = result.Steps, result.Duration
	var scriptErr *expand.Error
	if errors.As(err, &scriptErr) {
		run.Outcome, run.Error = domain.ExpansionFailed, ErrorMessage(err)
		if err := p.Store.SaveExpansion(ctx, run); err != nil {
			return err
		}
		return Permanent(fmt.Errorf("expander %q: %w", e.Name, err))
	}
	if err != nil {
		return Permanent(err)
	}

	kept, dropped := CheckLinks(page.URL, item, result.Links, e.AllowSameSite)
	run.Kept, run.Dropped = len(kept), dropped
	if len(kept) == 0 {
		run.Outcome = domain.ExpansionEmpty
		if err := p.Store.SaveExpansion(ctx, run); err != nil {
			return err
		}
		return Permanent(fmt.Errorf("expander %q: %w", e.Name, ErrExpanderKeptNothing))
	}

	run.Outcome = domain.ExpansionExpanded
	return p.Transaction(ctx, func(ctx context.Context) error {
		ids, err := p.Store.InsertItems(ctx, item.SourceID, kept, run.At)
		if err != nil {
			return err
		}
		run.NewItems = len(ids)
		if err := p.Store.SaveExpansion(ctx, run); err != nil {
			return err
		}
		if err := p.Store.MarkExpanded(ctx, item.ID); err != nil {
			return err
		}
		if len(ids) == 0 || p.Enqueue == nil {
			return nil
		}

		return p.Enqueue(ctx, ids)
	})
}
