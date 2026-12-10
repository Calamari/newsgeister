package domain

import "time"

// ItemState is a step of the ingest state machine (architecture §5):
// discovered → fetched → extracted → (enriched, phase 2) → ready,
// or failed / duplicate.
type ItemState string

const (
	StateDiscovered ItemState = "discovered"
	StateFetched    ItemState = "fetched"
	StateExtracted  ItemState = "extracted"
	StateEnriched   ItemState = "enriched"
	StateReady      ItemState = "ready"
	StateFailed     ItemState = "failed"
	StateDuplicate  ItemState = "duplicate"
)

// Finished reports whether ingest is done with an item in this state.
func (s ItemState) Finished() bool {
	switch s {
	case StateDiscovered, StateFetched, StateExtracted:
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
	Error       string
	CreatedAt   time.Time
}

// Content is an item's extracted main content (ADR 0005).
type Content struct {
	ItemID           int64
	Text             string
	HTML             string
	ExtractedAt      time.Time
	ExtractorVersion string
}
