package domain

import "time"

// ItemState is a step of the ingest state machine (architecture §5):
// discovered → fetched → extracted → enriched → ready, or failed /
// duplicate / skipped / expanded.
type ItemState string

const (
	StateDiscovered ItemState = "discovered"
	StateFetched    ItemState = "fetched"
	StateExtracted  ItemState = "extracted"
	StateEnriched   ItemState = "enriched"
	StateReady      ItemState = "ready"
	StateFailed     ItemState = "failed"
	StateDuplicate  ItemState = "duplicate"
	// StateSkipped is an item without article text, neither on its page nor
	// in its feed entry: a video, a live page, a section page. It isn't a
	// failure.
	StateSkipped ItemState = "skipped"
	// StateExpanded is a digest entry (a newsletter issue) that became one
	// item per linked article; it is never scored or shown itself.
	StateExpanded ItemState = "expanded"
)

// Finished reports whether ingest is done with an item in this state.
func (s ItemState) Finished() bool {
	switch s {
	case StateDiscovered, StateFetched, StateExtracted, StateEnriched:
		return false
	default:
		return true
	}
}

// Item is one article of a source.
type Item struct {
	ID             int64
	SourceID       int64
	URL            string
	CanonicalURL   string
	GUID           string
	Title          string
	Author         string
	PublishedAt    *time.Time
	ImageURL       string
	Language       string
	State          ItemState
	Simhash        *uint64
	ClusterID      *int64
	DuplicateOf    *int64
	ReadingMinutes int
	FetchedAt      *time.Time
	// FetchedURL and ContentType describe the fetched page: where it was
	// after redirects, and its media type and charset.
	FetchedURL  string
	ContentType string
	// FeedContent is the feed entry's own content, ContentOrigin where the
	// extracted text came from: "page" or "feed".
	FeedContent   string
	ContentOrigin string
	Error         string
	CreatedAt     time.Time
	// ParentItemID is the digest item (a newsletter issue) this article was
	// linked from (ADR 0012); such an item is never expanded itself.
	ParentItemID *int64
}

// Content is an item's extracted main content (ADR 0005).
type Content struct {
	ItemID           int64
	Text             string
	HTML             string
	ExtractedAt      time.Time
	ExtractorVersion string
}
