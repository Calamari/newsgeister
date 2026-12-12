package jobs

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"go.laravel.com/queue"

	"app/internal/images"
	"app/internal/ingest"
	"app/services"
)

// QueueImages takes the fetching of articles' pictures. It comes after
// ingest and the preview scoring, and before the scoring backlog, which a
// picture never waits for and never holds up.
const QueueImages = "images"

// FetchItemImage fetches an item's picture (its og:image or the feed's
// image), stores it in the widths the tiles use and records it, or why it
// can't be used: the tile then draws its generated cover. It never fails
// the item.
type FetchItemImage struct {
	ItemID int64 `json:"item_id"`
}

func (FetchItemImage) JobName() string { return "items.image" }

// JobOptions: three tries for a network or server error, then the
// generated cover stays. Releases for a busy host or busy decoders don't
// count.
func (FetchItemImage) JobOptions() queue.Options {
	return queue.Options{
		Queue:     QueueImages,
		RetryFor:  2 * time.Hour,
		MaxErrors: 3,
		Backoff:   []time.Duration{2 * time.Minute, 15 * time.Minute},
		Timeout:   time.Minute,
	}
}

func (j FetchItemImage) Handle(ctx context.Context) error {
	err := services.From(ctx).Images.Fetch(ctx, j.ItemID)
	var busy *ingest.BusyError
	switch {
	case errors.As(err, &busy):
		return queue.Release(busy.RetryAfter + rand.N(time.Minute))
	case errors.Is(err, images.ErrBusy):
		// Every decoder of this worker is taken (a slow picture holds
		// its slot to the end): another worker or a later turn.
		return queue.Release(30*time.Second + rand.N(time.Minute))
	}

	return err
}

func (j FetchItemImage) Failed(ctx context.Context, err error) error {
	s := services.From(ctx)
	c, cerr := s.Store.ImageCandidate(ctx, j.ItemID)
	if cerr != nil {
		return nil
	}
	slog.InfoContext(ctx, "No picture for the item; its tile shows the generated cover.",
		"item", j.ItemID, "reason", images.Reason(err), "error", err)

	return s.Images.Fail(ctx, j.ItemID, c.ImageURL, err)
}

// EnqueueImage queues the fetching of an item's picture. Inside a
// transaction the job is pushed after the commit.
func EnqueueImage(ctx context.Context, id int64) error {
	_, err := queue.Dispatch(ctx, FetchItemImage{ItemID: id})

	return err
}
