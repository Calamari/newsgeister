package billing

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/queue"

	"app/internal/billing"
	"app/internal/store"
	"app/services"
)

// ErrSignature is returned for a webhook request that isn't Stripe's.
var ErrSignature = billing.ErrSignature

// Receive takes a webhook request: it verifies the signature, notes the
// event by its id and queues its work on the billing queue. The answer is
// quick; the work (reading the subscription from Stripe) is the job's. An
// event seen and processed before does nothing; one seen but not processed
// yet is queued again, which is safe since a sync only reads Stripe's
// current state.
func Receive(ctx context.Context, payload []byte, signature string) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return ErrOff
	}
	event, err := billing.ParseEvent(payload, signature, svc.Billing.WebhookSecret)
	if err != nil {
		return err
	}
	if !event.Handled() {
		return nil
	}
	if event.CustomerID == "" {
		slog.WarnContext(ctx, "A Stripe event without a customer was ignored.", "event", event.ID, "type", event.Type)
		return nil
	}
	state, err := svc.Store.RecordStripeEvent(ctx, event.ID, event.Type, event.CustomerID)
	if err != nil || state == store.EventDone || state == store.EventQueued {
		return err
	}
	_, err = queue.Dispatch(ctx, SyncCustomer{EventID: event.ID, CustomerID: event.CustomerID, ClientReferenceID: event.ClientReferenceID})

	return err
}

// SyncCustomer is the work of a webhook event: read the customer's
// subscriptions from Stripe, store them and set the person's plan. The
// person is found through billing_customers, which only the signed-in
// person's own Checkout start writes; an event can't reach anyone else.
type SyncCustomer struct {
	EventID    string `json:"event_id"`
	CustomerID string `json:"customer_id"`
	// ClientReferenceID is the person a Checkout session was made for; it
	// must be the customer's person.
	ClientReferenceID string `json:"client_reference_id,omitempty"`
}

func (SyncCustomer) JobName() string { return "billing.sync" }

func (SyncCustomer) JobOptions() queue.Options {
	return queue.Options{
		Queue:   Queue,
		Tries:   6,
		Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour},
		Timeout: time.Minute,
	}
}

func (j SyncCustomer) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	userID, ok, err := svc.Store.BillingCustomerUser(ctx, j.CustomerID)
	if err != nil {
		return err
	}
	switch {
	case !ok:
		// A customer made outside the app (in the dashboard, or by an
		// account whose billing was closed): nobody's plan to change.
		slog.WarnContext(ctx, "A Stripe event for a customer the app doesn't know was ignored.", "event", j.EventID, "customer", j.CustomerID)
	case j.ClientReferenceID != "" && j.ClientReferenceID != userIDString(userID):
		// The session was made for someone else than the customer's person.
		// The sync below reads and writes only the customer's own person.
		slog.WarnContext(ctx, "A Checkout session's person isn't its customer's; the customer's person is synced.",
			"event", j.EventID, "customer", j.CustomerID, "user", userID)
		fallthrough
	default:
		if err := Sync(ctx, userID); err != nil {
			return err
		}
	}
	if j.EventID == "" {
		return nil
	}

	return svc.Store.MarkStripeEventProcessed(ctx, j.EventID)
}

// CheckSubscriptions runs hourly: it syncs the people whose paid
// subscription should have renewed or ended more than an hour ago (a lost
// webhook would leave them paid for good), processes events whose job was
// lost, and forgets processed events after 30 days.
type CheckSubscriptions struct{}

func (CheckSubscriptions) JobName() string { return "billing.check" }

func (CheckSubscriptions) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Timeout: 10 * time.Minute}
}

func (CheckSubscriptions) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil
	}
	now := date.Now(ctx)
	var errs []error
	overdue, err := svc.Store.OverdueSubscriptions(ctx, now, time.Hour, 500)
	if err != nil {
		return err
	}
	for _, userID := range overdue {
		if err := Sync(ctx, userID); err != nil {
			errs = append(errs, err)
		}
	}
	lost, err := svc.Store.UnprocessedStripeEvents(ctx, now.Add(-3*24*time.Hour), now.Add(-15*time.Minute), 500)
	if err != nil {
		return err
	}
	for _, e := range lost {
		if err := (SyncCustomer{EventID: e.ID, CustomerID: e.CustomerID}).Handle(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if _, err := svc.Store.PruneStripeEvents(ctx, now.Add(-30*24*time.Hour)); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		slog.ErrorContext(ctx, "Some billing checks failed.", "failed", len(errs), "first", errs[0])
		return errors.Join(errs...)
	}

	return nil
}

// dashboardPath is the Stripe dashboard's path for an object, for the admin.
func dashboardPath(ctx context.Context, kind, id string) string {
	base := "https://dashboard.stripe.com/"
	if services.From(ctx).Billing.Test {
		base += "test/"
	}

	return base + kind + "/" + strings.TrimSpace(id)
}

// CustomerDashboardURL links a customer in the Stripe dashboard.
func CustomerDashboardURL(ctx context.Context, customerID string) string {
	if customerID == "" {
		return ""
	}

	return dashboardPath(ctx, "customers", customerID)
}
