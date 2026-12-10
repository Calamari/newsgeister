package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"app/internal/domain"
)

// ErrNotFound is returned by a Store for a row that doesn't exist.
var ErrNotFound = errors.New("not found")

// Store is the database side of ingest. internal/store implements it on
// Postgres.
type Store interface {
	// ClaimDueSources leases up to limit due, unpaused sources until
	// leaseUntil, so that no other fetcher claims them meanwhile.
	ClaimDueSources(ctx context.Context, now, leaseUntil time.Time, limit int) ([]domain.Source, error)
	RecordFetch(ctx context.Context, sourceID int64, outcome FetchOutcome) error
	// InsertItems adds entries as discovered items, skipping those the
	// source already has, and returns the IDs of the new ones.
	InsertItems(ctx context.Context, sourceID int64, entries []Entry, now time.Time) ([]int64, error)

	Item(ctx context.Context, id int64) (domain.Item, error)
	MarkFetched(ctx context.Context, id int64, fetchedAt time.Time) error
	// SaveExtraction stores the content and the item's extracted fields
	// (canonical URL, simhash, reading minutes, missing metadata) and moves
	// it to extracted.
	SaveExtraction(ctx context.Context, item domain.Item, content domain.Content) error
	// ItemWithCanonicalURL finds another item of the source with this
	// canonical URL.
	ItemWithCanonicalURL(ctx context.Context, sourceID int64, canonicalURL string, exceptID int64) (int64, error)
	// NearDuplicate finds the original of a near-duplicate: an item created
	// since `since` whose simhash is at most maxDistance bits away, that is
	// ready (or extracted with a smaller ID, so two copies processed at the
	// same time agree on which one is the original).
	NearDuplicate(ctx context.Context, item domain.Item, since time.Time, maxDistance int) (int64, error)
	MarkReady(ctx context.Context, id int64) error
	MarkDuplicate(ctx context.Context, id, originalID int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
	// ResetToDiscovered sends an item back to be fetched again.
	ResetToDiscovered(ctx context.Context, id int64) error
}

// FetchOutcome is what a feed fetch changes on its source.
type FetchOutcome struct {
	FetchedAt           time.Time
	NextFetchAt         time.Time
	Interval            time.Duration
	Health              domain.Health
	ConsecutiveFailures int
	// Error is the failure's message, empty after a success.
	Error string

	ETag, LastModified string
	// Kind, Title, SiteURL and Language come from the feed; the store fills
	// them in where the source has none (Kind always follows the feed).
	Kind                     domain.SourceKind
	Title, SiteURL, Language string
}

// RawStore keeps fetched HTML in object storage for re-extraction.
type RawStore interface {
	Put(ctx context.Context, key string, body []byte) error
	// Get returns an error matching fs.ErrNotExist for a missing key.
	Get(ctx context.Context, key string) ([]byte, error)
}

// Transaction runs fn in a database transaction: the queries fn makes with
// its ctx join it, and jobs enqueued with it are pushed after the commit.
type Transaction func(ctx context.Context, fn func(ctx context.Context) error) error

// RawKey is where an item's HTML fetched at t is stored.
func RawKey(itemID int64, t time.Time) string {
	return fmt.Sprintf("raw/%s/%d.html", t.UTC().Format("2006/01/02"), itemID)
}
