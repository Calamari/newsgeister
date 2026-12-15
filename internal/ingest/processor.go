package ingest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"time"

	"code.dny.dev/ssrf"

	"app/internal/domain"
	"app/internal/ingest/expand"
)

// Processor takes an item from discovered to extracted: fetch the article,
// keep the raw HTML, extract the main content (or take the feed entry's),
// deduplicate, and hand items that aren't copies to enrichment. Every step
// is safe to run again; a crashed run continues from the item's state.
type Processor struct {
	Config Config
	Client *Client
	Store  Store
	Raw    RawStore
	// Transaction wraps the dedup of an item, which holds its simhash locks.
	Transaction Transaction
	// Enrich queues the enrichment of an item that passed dedup; it runs in
	// dedup's transaction, so the job is pushed after the commit. Nil leaves
	// the item extracted.
	Enrich func(ctx context.Context, id int64) error
	// Enqueue queues the processing of the items an expanded digest
	// became; it runs in the expansion's transaction.
	Enqueue func(ctx context.Context, ids []int64) error
	// ExpandLimits bound each run of an expander script.
	ExpandLimits expand.Limits
	Now          func(ctx context.Context) time.Time
}

// Process moves item id forward as far as it can. Failures that a retry can't
// fix mark the item failed and return nil. Other errors (a busy host, network
// and server errors, the database) are returned for the queue to retry.
func (p *Processor) Process(ctx context.Context, id int64) error {
	item, err := p.Store.Item(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !item.State.Finished() {
		if err := p.Store.TouchItem(ctx, id); err != nil {
			return err
		}
	}

	err = p.advance(ctx, item)
	if err != nil && IsPermanent(err) {
		return p.Store.MarkFailed(ctx, id, ErrorMessage(err))
	}

	return err
}

// Fail marks an item failed after its last attempt.
func (p *Processor) Fail(ctx context.Context, id int64, cause error) error {
	return p.Store.MarkFailed(ctx, id, ErrorMessage(cause))
}

func (p *Processor) advance(ctx context.Context, item domain.Item) error {
	var page *Response
	switch item.State {
	case domain.StateDiscovered:
	case domain.StateFetched:
		var err error
		page, err = p.stored(ctx, item)
		if errors.Is(err, fs.ErrNotExist) {
			if err := p.Store.ResetToDiscovered(ctx, item.ID); err != nil {
				return err
			}
			item.State = domain.StateDiscovered
		} else if err != nil {
			return err
		} else if tdm := TDMFromHTML(page.Body, page.Header.Get("Content-Type")); tdm.Reserved {
			// Fetched before reservations were looked for.
			return p.reserve(ctx, item, tdm)
		} else if handled, err := p.expandEntry(ctx, item); handled || err != nil {
			// A digest run again after an expander for its feed entry was
			// added: it was fetched before that one existed.
			return err
		}
	case domain.StateExtracted:
		return p.dedup(ctx, item)
	case domain.StateEnriched:
		return p.enrich(ctx, item.ID)
	default:
		return nil
	}

	if item.State == domain.StateDiscovered {
		if handled, err := p.expandEntry(ctx, item); handled || err != nil {
			return err
		}
		var err error
		var tdm TDM
		page, tdm, err = p.fetch(ctx, item)
		if tdm.Reserved {
			return p.reserve(ctx, item, tdm)
		}
		if IsPermanent(err) {
			// A digest's entry is a list of links, never an article of its
			// own, so its feed content doesn't stand in for its page.
			if digest, digestErr := p.digestEntry(ctx, item); digestErr != nil || digest {
				return cmp.Or(digestErr, err)
			}
			return p.fromFeed(ctx, item, err)
		}
		if err != nil {
			return err
		}
	}

	if handled, err := p.expandPage(ctx, item, page); handled || err != nil {
		return err
	}

	item, err := p.extract(ctx, item, page)
	if errors.Is(err, ErrNotArticle) || errors.Is(err, ErrNoContent) {
		return p.fromFeed(ctx, item, err)
	}
	if err != nil {
		return err
	}
	if item.State == domain.StateDuplicate {
		return nil
	}

	return p.dedup(ctx, item)
}

// fromFeed stands in the feed entry's own content for an article page that
// can't be fetched (cause is permanent) or has no article text. Without
// enough feed content, an item without text is skipped; one whose page
// failed fails with that cause.
func (p *Processor) fromFeed(ctx context.Context, item domain.Item, cause error) error {
	extraction, err := ExtractFeedContent(item.FeedContent, p.Config.MinFeedWords)
	switch {
	case err == nil:
	case errors.Is(cause, ErrNotArticle) || errors.Is(cause, ErrNoContent):
		return p.Store.MarkSkipped(ctx, item.ID, ErrorMessage(cause))
	default:
		return cause
	}

	item.ContentOrigin = "feed"
	item, err = p.save(ctx, item, extraction)
	if err != nil {
		return err
	}

	return p.dedup(ctx, item)
}

// fetch fetches the item's page and keeps its raw HTML, unless the
// rightsholder reserves text and data mining: in the origin's
// tdmrep.json, the page's response headers or its meta tags, each
// superseding the one before (TDMRep). A reserved page isn't stored; its
// reservation comes back instead.
func (p *Processor) fetch(ctx context.Context, item domain.Item) (*Response, TDM, error) {
	tdm, err := p.Client.TDMFile(ctx, item.URL, p.Config.ArticleMaxWait)
	if err != nil && !IsPermanent(err) {
		return nil, TDM{}, err
	}
	if tdm.Reserved {
		return nil, tdm, nil
	}

	header := http.Header{}
	header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.5")

	res, err := p.Client.Get(ctx, item.URL, header, p.Config.ArticleMaxWait)
	if err != nil {
		return nil, TDM{}, err
	}
	if originOf(res.URL.String()) != originOf(item.URL) {
		// Redirected to another site: its file applies.
		if tdm, err = p.Client.TDMFile(ctx, res.URL.String(), p.Config.ArticleMaxWait); err != nil && !IsPermanent(err) {
			return nil, TDM{}, err
		}
	}
	tdm = tdm.Override(TDMFromHeader(res.Header))
	if !IsHTML(res.Header.Get("Content-Type")) {
		if tdm.Reserved {
			return nil, tdm, nil
		}
		return nil, TDM{}, Permanent(fmt.Errorf("not an HTML page (%s)", res.Header.Get("Content-Type")))
	}
	if tdm = tdm.Override(TDMFromHTML(res.Body, res.Header.Get("Content-Type"))); tdm.Reserved {
		return nil, tdm, nil
	}

	fetchedAt := p.Now(ctx)
	if err := p.Raw.Put(ctx, RawKey(item.ID, fetchedAt), res.Body); err != nil {
		return nil, TDM{}, fmt.Errorf("store raw HTML: %w", err)
	}
	if err := p.Store.MarkFetched(ctx, item.ID, fetchedAt, res.URL.String(), res.Header.Get("Content-Type")); err != nil {
		return nil, TDM{}, err
	}

	return res, tdm, nil
}

// reserve keeps only the item's title, link and a short excerpt of its
// feed entry, and sends it on without a model reading it (ADR 0009).
func (p *Processor) reserve(ctx context.Context, item domain.Item, tdm TDM) error {
	if item.FetchedAt != nil {
		if err := p.Raw.Delete(ctx, RawKey(item.ID, *item.FetchedAt)); err != nil {
			return fmt.Errorf("delete raw HTML: %w", err)
		}
	}
	// A digest issue isn't an article, and no script may read a reserved
	// page to find the articles in it: the issue fails (ADR 0012).
	if digest, err := p.digestEntry(ctx, item); err != nil {
		return err
	} else if digest {
		return Permanent(ErrDigestReserved)
	}
	excerpt := Excerpt(item.FeedContent, domain.ExcerptLength)
	if err := p.Store.MarkReserved(ctx, item.ID, excerpt, tdm.Policy, p.Now(ctx)); err != nil {
		return err
	}
	item.Simhash = nil
	item.State = domain.StateExtracted

	return p.dedup(ctx, item)
}

// originOf is the scheme and host of an address.
func originOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}

	return u.Scheme + "://" + u.Host
}

// stored reads the raw HTML of an item fetched in an earlier attempt, with
// the address and content type it was fetched with, so that relative links
// and the charset come out as they did the first time.
func (p *Processor) stored(ctx context.Context, item domain.Item) (*Response, error) {
	if item.FetchedAt == nil {
		return nil, fs.ErrNotExist
	}

	body, err := p.Raw.Get(ctx, RawKey(item.ID, *item.FetchedAt))
	if err != nil {
		return nil, err
	}
	pageURL, err := url.Parse(cmp.Or(item.FetchedURL, item.URL))
	if err != nil {
		return nil, Permanent(err)
	}
	header := http.Header{}
	if item.ContentType != "" {
		header.Set("Content-Type", item.ContentType)
	}

	return &Response{URL: pageURL, Header: header, Body: body}, nil
}

// extract stores the item's main content. An item whose canonical URL
// another item of its source already has becomes a duplicate of that item.
func (p *Processor) extract(ctx context.Context, item domain.Item, page *Response) (domain.Item, error) {
	extraction, err := Extract(page.Body, page.Header.Get("Content-Type"), page.URL)
	if err != nil {
		return item, Permanent(err)
	}

	if c := Canonicalize(extraction.CanonicalURL); c != "" && usableCanonical(c, page.URL.String()) {
		item.CanonicalURL = c
	}
	if item.CanonicalURL != "" {
		owner, err := p.Store.ItemWithCanonicalURL(ctx, item.SourceID, item.CanonicalURL, item.ID)
		switch {
		case err == nil:
			item.State = domain.StateDuplicate
			return item, p.Store.MarkDuplicate(ctx, item.ID, owner)
		case !errors.Is(err, ErrNotFound):
			return item, err
		}
	}

	item.ContentOrigin = "page"

	return p.save(ctx, item, extraction)
}

// save stores an extraction as the item's content and moves it to
// extracted.
func (p *Processor) save(ctx context.Context, item domain.Item, extraction Extraction) (domain.Item, error) {
	fillMissing(&item, extraction)
	item.ReadingMinutes = ReadingMinutes(extraction.Words)
	item.Simhash = nil
	if extraction.Words >= p.Config.MinDedupWords {
		hash := Simhash(extraction.Text)
		item.Simhash = &hash
	}

	content := domain.Content{
		ItemID:           item.ID,
		Text:             extraction.Text,
		HTML:             extraction.HTML,
		ExtractedAt:      p.Now(ctx),
		ExtractorVersion: ExtractorVersion(),
	}
	if err := p.Store.SaveExtraction(ctx, item, content); err != nil {
		return item, err
	}
	item.State = domain.StateExtracted

	return item, nil
}

// dedup marks a near-copy of a recent item as its duplicate, and sends
// everything else on to enrichment. Items without a simhash (short texts)
// are never duplicates.
func (p *Processor) dedup(ctx context.Context, item domain.Item) error {
	if item.Simhash == nil {
		if err := p.Store.MarkUnique(ctx, item.ID); err != nil {
			return err
		}
		return p.enrich(ctx, item.ID)
	}

	since := p.Now(ctx).Add(-p.Config.DedupWindow)
	maxDistance := p.Config.MaxHammingDistance

	return p.Transaction(ctx, func(ctx context.Context) error {
		if err := p.Store.LockSimhash(ctx, *item.Simhash, maxDistance); err != nil {
			return err
		}

		original, err := p.Store.NearDuplicate(ctx, item, since, maxDistance)
		switch {
		case errors.Is(err, ErrNotFound):
			if err := p.Store.MarkUnique(ctx, item.ID); err != nil {
				return err
			}
			return p.enrich(ctx, item.ID)
		case err != nil:
			return err
		default:
			return p.Store.MarkDuplicate(ctx, item.ID, original)
		}
	})
}

func (p *Processor) enrich(ctx context.Context, id int64) error {
	if p.Enrich == nil {
		return nil
	}

	return p.Enrich(ctx, id)
}

func fillMissing(item *domain.Item, extraction Extraction) {
	if item.Title == "" {
		item.Title = extraction.Title
	}
	if item.Author == "" {
		item.Author = extraction.Byline
	}
	if item.ImageURL == "" {
		item.ImageURL = extraction.ImageURL
	}
	if extraction.Language != "" {
		item.Language = extraction.Language
	}
	if item.PublishedAt == nil {
		item.PublishedAt = extraction.PublishedAt
	}
}

// IsHTML reports whether a response of contentType is an HTML page; no
// type counts as one.
func IsHTML(contentType string) bool {
	if contentType == "" {
		return true
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}

	return mediaType == "text/html" || mediaType == "application/xhtml+xml"
}

// PermanentError is a failure that retrying won't fix.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

func Permanent(err error) error { return &PermanentError{Err: err} }

// IsPermanent reports whether err can't be fixed by trying again: a page
// robots.txt forbids, a client error, an oversized or unsupported page, an
// address we may not connect to (with or without a proxy).
func IsPermanent(err error) bool {
	var permanent *PermanentError
	if errors.As(err, &permanent) {
		return true
	}

	var status *HTTPError
	if errors.As(err, &status) {
		switch status.StatusCode {
		case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
			return false
		}
		return status.StatusCode >= 400 && status.StatusCode < 500
	}

	return errors.Is(err, ErrRobotsDisallowed) ||
		errors.Is(err, ErrBodyTooLarge) ||
		errors.Is(err, ErrUnsupportedURL) ||
		errors.Is(err, ErrTooManyRedirects) ||
		errors.Is(err, ssrf.ErrProhibitedIP) ||
		errors.Is(err, ssrf.ErrProhibitedNetwork) ||
		errors.Is(err, ssrf.ErrProhibitedPort)
}
