package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/internal/ingest"
	"app/internal/store"
	"app/services"
)

// The queues of "Add a source": the discovery and the preview items' fetch
// on QueueDiscovery, their enrichment on QueueEnrichPreview. Workers list
// them first, so a preview doesn't wait behind the backlog.
const (
	QueueDiscovery     = "discovery"
	QueueEnrichPreview = "enrich-preview"
)

// QueueReading takes the jobs that follow a person's reading, such as the
// taste update after a vote, so they never wait behind ingest or scoring.
const QueueReading = "reading"

// Queues are the job queues in the order a worker should take them: what a
// person waits for first, then ingest, then scoring, which can take hours
// behind a slow model. Account mail has its own queue ahead of them all
// (accounts.MailQueue).
var Queues = []string{QueueDiscovery, QueueReading, QueueAgent, "default", QueueEnrichPreview, QueueImages, "enrich", "summaries", QueueLabels, "shadow"}

// previewItems is how many of a new feed's latest entries are fetched and
// scored for the preview.
const previewItems = 3

// DiscoverSource looks at the address of a source discovery: it finds the
// feeds, adds each as a source (not activated) and queues its latest entries
// for scoring, so the page can show them.
type DiscoverSource struct {
	DiscoveryID int64 `json:"discovery_id"`
}

func (DiscoverSource) JobName() string { return "sources.discover" }

// JobOptions allow a second attempt: after an error, or after a worker
// stopped during the first (Ctrl+C, a deploy).
func (DiscoverSource) JobOptions() queue.Options {
	return queue.Options{Queue: QueueDiscovery, Tries: 2, MaxErrors: 2, Backoff: []time.Duration{10 * time.Second}, Timeout: 2 * time.Minute}
}

func (j DiscoverSource) Handle(ctx context.Context) error {
	s := services.From(ctx)
	d, err := s.Store.Discovery(ctx, j.DiscoveryID)
	if errors.Is(err, ingest.ErrNotFound) {
		return nil
	}
	if err != nil || d.Status != store.DiscoveryPending {
		return err
	}

	known, ok, err := s.Store.KnownSource(ctx, d.URL)
	if err != nil {
		return err
	}
	if ok {
		return s.Store.FinishDiscovery(ctx, d.ID, []store.DiscoveryOption{known})
	}

	now := date.Now(ctx)
	feeds, err := s.Client.Discover(ctx, d.URL, now)
	if err != nil {
		slog.InfoContext(ctx, "No source at the address.", "discovery", d.ID, "error", err)
		return s.Store.FailDiscovery(ctx, d.ID, discoveryMessage(err))
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		options := make([]store.DiscoveryOption, 0, len(feeds))
		for _, feed := range feeds {
			option, err := s.Store.PreviewSource(ctx, feed)
			if err != nil {
				return err
			}
			options = append(options, option)
			if option.Known {
				continue
			}

			ids, err := s.Store.InsertItems(ctx, option.SourceID, feed.Entries[:min(previewItems, len(feed.Entries))], now)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if _, err := queue.OnQueue(QueueDiscovery).Dispatch(ctx, ProcessItem{ItemID: id, Preview: true}); err != nil {
					return err
				}
			}
		}

		return s.Store.FinishDiscovery(ctx, d.ID, options)
	})
}

func (j DiscoverSource) Failed(ctx context.Context, err error) error {
	return services.From(ctx).Store.FailDiscovery(ctx, j.DiscoveryID, "We couldn't check this address just now. Please try again.")
}

// discoveryMessage says why an address gave no source, without the details
// of our network.
func discoveryMessage(err error) string {
	var status *ingest.HTTPError
	switch {
	case ingest.IsProhibitedAddress(err):
		return "This address points to a private or local network. NewsGeister only reads public websites."
	case errors.Is(err, ingest.ErrUnsupportedURL):
		return "That is not a web address. It should start with https:// or http://."
	case errors.Is(err, ingest.ErrRobotsDisallowed):
		return "The site's robots.txt asks robots not to read this address, so we leave it alone."
	case errors.Is(err, ingest.ErrNoFeed):
		return "We found no RSS or Atom feed at this address. If you know the feed's address, paste that instead."
	case errors.As(err, &status):
		return "The site answered " + status.Error() + "."
	case errors.Is(err, ingest.ErrBodyTooLarge):
		return "The page is too large for us to read."
	}

	return "We couldn't reach this address. Check it and try again."
}
