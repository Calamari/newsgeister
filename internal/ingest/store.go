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
	// TouchItem marks the item as being worked on now.
	TouchItem(ctx context.Context, id int64) error
	// MarkFetched records that the item's page, which ended up at finalURL
	// with contentType, is stored as raw HTML.
	MarkFetched(ctx context.Context, id int64, fetchedAt time.Time, finalURL, contentType string) error
	// SaveExtraction stores the content and the item's extracted fields
	// (canonical URL, simhash, reading minutes, missing metadata) and moves
	// it to extracted.
	SaveExtraction(ctx context.Context, item domain.Item, content domain.Content) error
	// ItemWithCanonicalURL finds another item of the source with this
	// canonical URL that hasn't failed.
	ItemWithCanonicalURL(ctx context.Context, sourceID int64, canonicalURL string, exceptID int64) (int64, error)
	// LockSimhash serialises, until the transaction ends, the dedup of items
	// whose simhashes may be within maxDistance of hash, so that two copies
	// processed at the same time can't both become ready.
	LockSimhash(ctx context.Context, hash uint64, maxDistance int) error
	// NearDuplicate finds the original of a near-duplicate: an item created
	// since `since` that passed dedup itself, whose simhash is at most
	// maxDistance bits away.
	NearDuplicate(ctx context.Context, item domain.Item, since time.Time, maxDistance int) (int64, error)
	// MarkUnique records that the item passed dedup: it starts its own
	// cluster and stays extracted until enrichment.
	MarkUnique(ctx context.Context, id int64) error
	// MarkDuplicate puts the item into the original's cluster, together with
	// any items that had joined its own.
	MarkDuplicate(ctx context.Context, id, originalID int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
	// MarkSkipped records that the item has no text to read, and why.
	MarkSkipped(ctx context.Context, id int64, reason string) error
	// ResetToDiscovered sends an item back to be fetched again.
	ResetToDiscovered(ctx context.Context, id int64) error
	// MarkReserved records a text and data mining reservation on the item
	// and its source: the item keeps its title, link and the feed entry's
	// excerpt, loses any stored text, and moves to extracted without a
	// simhash (ADR 0009).
	MarkReserved(ctx context.Context, id int64, excerpt, policy string, at time.Time) error

	// ExpandersFor returns the switched-on expanders that may apply to the
	// source's items, and whether the source is a digest.
	ExpandersFor(ctx context.Context, sourceID int64) (ExpanderSet, error)
	// SaveExpansion records a run of an expander and updates the
	// expander's health with its outcome.
	SaveExpansion(ctx context.Context, run Expansion) error
	// MarkExpanded moves a digest item whose links became items to
	// expanded.
	MarkExpanded(ctx context.Context, id int64) error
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
	// Delete removes a key; a missing key is no error.
	Delete(ctx context.Context, key string) error
}

// Transaction runs fn in a database transaction: the queries fn makes with
// its ctx join it, and jobs enqueued with it are pushed after the commit.
type Transaction func(ctx context.Context, fn func(ctx context.Context) error) error

// RawKey is where an item's HTML fetched at t is stored.
func RawKey(itemID int64, t time.Time) string {
	return fmt.Sprintf("raw/%s/%d.html", t.UTC().Format("2006/01/02"), itemID)
}
