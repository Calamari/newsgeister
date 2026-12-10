package domain

import "time"

// SourceKind is how a source is read. Until launch every source is a feed.
type SourceKind string

const (
	KindRSS  SourceKind = "rss"
	KindAtom SourceKind = "atom"
	KindPage SourceKind = "page"
)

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
