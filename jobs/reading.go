package jobs

import (
	"context"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/rank"
	"app/services"
)

// tasteVotes is how many of a person's latest votes make their taste.
const tasteVotes = 500

// UpdateTaste recomputes a person's taste vector from their votes.
type UpdateTaste struct {
	UserID int64 `json:"user_id"`
}

func (UpdateTaste) JobName() string { return "users.taste" }

func (UpdateTaste) JobOptions() queue.Options {
	return queue.Options{
		Queue:     QueueReading,
		Tries:     3,
		MaxErrors: 3,
		Backoff:   []time.Duration{10 * time.Second, time.Minute},
		Timeout:   time.Minute,
	}
}

func (j UpdateTaste) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	st := svc.Store
	// Embeddings of another model would make a meaningless average.
	votes, err := st.TasteVotes(ctx, j.UserID, svc.Stream.TasteModel, tasteVotes)
	if err != nil {
		return err
	}

	return st.SaveTaste(ctx, j.UserID, rank.Taste(votes, date.Now(ctx), rank.TasteHalfLife), len(votes))
}

// CreateEventPartitions adds the events partitions of this month and the
// next two ahead of time.
type CreateEventPartitions struct{}

func (CreateEventPartitions) JobName() string { return "events.partitions" }

func (CreateEventPartitions) Handle(ctx context.Context) error {
	return services.From(ctx).Store.EnsureEventPartitions(ctx, date.Now(ctx), 3)
}
