package domain

import "time"

// SourceKind is how a source is read. Until launch every source is a feed.
type SourceKind string

const (
	KindRSS  SourceKind = "rss"
	KindAtom SourceKind = "atom"
	KindPage SourceKind = "page"
)

// SourceCategory is what a source is about, as the catalogue groups it.
// Admins set it; a source without one has none ("").
type SourceCategory string

// SourceCategories are the categories a source can have. Their labels live
// in resources/js/components/StorySignals.tsx: add one there too.
var SourceCategories = []SourceCategory{"news", "politics", "business", "tech", "science", "culture", "sports", "media"}

// Health is a source's fetch status, shown on the admin page.
type Health string

const (
	HealthOK      Health = "ok"
	HealthFailing Health = "failing"
	HealthPaused  Health = "paused"
	// HealthLayoutChanged is reserved for page watching, after launch.
	HealthLayoutChanged Health = "layout_changed"
)

// Source is a feed (later also a web page) that the fetcher polls.
type Source struct {
	ID                  int64
	Kind                SourceKind
	URL                 string
	SiteURL             string
	Title               string
	Language            string
	Health              Health
	NextFetchAt         *time.Time
	FetchInterval       time.Duration
	ETag                string
	LastModified        string
	LastFetchedAt       *time.Time
	ConsecutiveFailures int
	LastError           string
}
