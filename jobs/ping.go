package jobs

import (
	"context"
	"log/slog"
	"time"
)

// Ping does no work. It checks that a dispatched job reaches a worker:
// `laravel queue:ping`, then watch the worker log it.
type Ping struct {
	SentAt time.Time `json:"sent_at"`
}

func (p Ping) Handle(ctx context.Context) error {
	slog.InfoContext(ctx, "Queue ping received.", "sent_at", p.SentAt)

	return nil
}
