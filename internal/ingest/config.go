package ingest

import (
	"net/url"
	"time"
)

// Config holds the ingest settings. services.New reads them from the
// environment; Defaults documents the values used when a variable is unset.
type Config struct {
	UserAgent    string
	Timeout      time.Duration
	MaxBodyBytes int64
	// HostDelay is the minimum gap between two requests to one host.
	HostDelay time.Duration
	RobotsTTL time.Duration
	// AllowPrivateNetworks lets requests reach loopback and private
	// addresses. Only tests (httptest servers) turn it on.
	AllowPrivateNetworks bool
	// HTTPProxy, when set, is the proxy all requests go through. The
	// environment's HTTPS_PROXY is deliberately not used (see newTransport).
	HTTPProxy *url.URL

	MinInterval     time.Duration
	MaxInterval     time.Duration
	DefaultInterval time.Duration
	// FailuresUntilFailing is how many failed fetches in a row turn a
	// source's health to failing.
	FailuresUntilFailing int
	// MaxEntryAge skips feed entries published longer ago than this, so a
	// new source doesn't pull in its whole archive.
	MaxEntryAge time.Duration

	// DedupWindow is how far back near-duplicates are searched.
	DedupWindow time.Duration
	// MaxHammingDistance is the largest simhash distance of a near-duplicate.
	MaxHammingDistance int
	// MinDedupWords: texts shorter than this are never marked duplicate,
	// because simhashes of short texts (teasers, paywall notes) collide.
	MinDedupWords int
	// MinFeedWords is how many words a feed entry's content needs to stand
	// in for an article page we can't fetch or read.
	MinFeedWords int

	// ArticleMaxWait is how long a worker waits for a busy host before it
	// releases the job back onto the queue.
	ArticleMaxWait time.Duration
}

func Defaults() Config {
	return Config{
		UserAgent:            "NewsGeisterBot/0.1 (+https://newsgeister.example/bot)",
		Timeout:              20 * time.Second,
		MaxBodyBytes:         5 << 20,
		HostDelay:            2 * time.Second,
		RobotsTTL:            24 * time.Hour,
		MinInterval:          10 * time.Minute,
		MaxInterval:          6 * time.Hour,
		DefaultInterval:      time.Hour,
		FailuresUntilFailing: 5,
		MaxEntryAge:          7 * 24 * time.Hour,
		DedupWindow:          7 * 24 * time.Hour,
		MaxHammingDistance:   3,
		MinDedupWords:        50,
		MinFeedWords:         60,
		ArticleMaxWait:       5 * time.Second,
	}
}
