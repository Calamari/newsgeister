package commands

import (
	"context"

	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/jobs"
)

// QueuePing dispatches a jobs.Ping to check the queue end to end.
type QueuePing struct{}

func (*QueuePing) Name() string        { return "queue:ping" }
func (*QueuePing) Description() string { return "Dispatch a no-op job to check the queue" }

func (*QueuePing) Run(ctx context.Context, c *console.Console) error {
	id, err := queue.Dispatch(ctx, jobs.Ping{SentAt: date.Now(ctx)})
	if err != nil {
		return err
	}

	c.Successf("Dispatched ping job %s.", id)

	return nil
}
