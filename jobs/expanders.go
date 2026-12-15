package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/expanders"
	"app/services"
)

// WriteExpanderDraft asks the assistant to write or adapt an expander's
// script (ADR 0012). It runs on the discovery queue: an admin waits for it
// on the page, as a person waits for "Add a source".
type WriteExpanderDraft struct {
	DraftID int64 `json:"draft_id"`
}

func (WriteExpanderDraft) JobName() string { return "expanders.draft" }

func (WriteExpanderDraft) JobOptions() queue.Options {
	return queue.Options{
		Tries:     3,
		MaxErrors: 3,
		Backoff:   []time.Duration{20 * time.Second, time.Minute},
		Timeout:   10 * time.Minute,
	}
}

func (j WriteExpanderDraft) Handle(ctx context.Context) error {
	return expanders.WriteDraft(ctx, j.DraftID)
}

// Failed records a draft whose model kept failing.
func (j WriteExpanderDraft) Failed(ctx context.Context, err error) error {
	return services.From(ctx).Store.FailExpanderDraft(ctx, j.DraftID, 0, "The assistant's model failed: "+err.Error())
}

// EnqueueExpanderDraft queues a draft on the discovery queue.
func EnqueueExpanderDraft(ctx context.Context, id int64) error {
	_, err := queue.OnQueue(QueueDiscovery).Dispatch(ctx, WriteExpanderDraft{DraftID: id})

	return err
}
