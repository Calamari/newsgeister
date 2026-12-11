package billing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/internal/billing"
	"app/internal/store"
	"app/services"
)

// ErrSignature is returned for a webhook request that isn't Stripe's.
var ErrSignature = billing.ErrSignature

// Receive takes a webhook request: it verifies the signature, queues the
// event's work on the billing queue and notes the event by its id. The
// answer is quick; the work (reading the subscription from Stripe) is the
// job's. An event processed before does nothing; one noted but not
// processed is queued again unless its job is still waiting in the
// database queue (any other queue gets it again, which is safe: a sync
// only reads Stripe's current state).
//
// The job is queued before the event is noted, so a noted event always has
// had a job: if queueing fails, nothing is noted and Stripe's redelivery
// finds the event new; if noting fails, the job runs anyway and marks the
// event processed itself. (Laravel Go's Dispatch queues after the commit,
// on the queue's own connection, so the two can't share a transaction.)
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
	state, err := svc.Store.StripeEventState(ctx, event.ID)
	if err != nil || state == store.EventDone {
		return err
	}
	if state == store.EventPending {
		waiting, err := jobWaiting(ctx, event.ID)
		if err != nil || waiting {
			return err
		}
	}
	job := SyncCustomer{EventID: event.ID, EventType: event.Type, CustomerID: event.CustomerID, ClientReferenceID: event.ClientReferenceID}
	if _, err := queue.Dispatch(ctx, job); err != nil {
		return err
	}
	_, err = svc.Store.RecordStripeEvent(ctx, event.ID, event.Type, event.CustomerID)

	return err
}

// jobWaiting reports whether the database queue holds the job of an event
// (waiting, delayed for a retry, or running). Other queues can't be asked.
func jobWaiting(ctx context.Context, eventID string) (bool, error) {
	cfg := config.From(ctx).Queue
	conn, ok := cfg.Connections[queue.From(ctx).DefaultConnection()]
	if !ok || conn.Driver != "database" {
		return false, nil
	}
	needle, err := json.Marshal(eventID)
	if err != nil {
		return false, err
	}

	return db.Table(cmp.Or(conn.Table, "jobs")).WhereEq("queue", Queue).
		WhereRaw("position(? in payload) > 0", `"event_id":`+string(needle)).Exists(ctx)
}

// SyncCustomer is the work of a webhook event: read the customer's
// subscriptions from Stripe, store them and set the person's plan. The
// person is found through billing_customers, which only the signed-in
// person's own Checkout start writes; an event can't reach anyone else.
// Without an event, it syncs UserID (Checkout found a subscription the
// stored rows may lack).
type SyncCustomer struct {
	EventID    string `json:"event_id,omitempty"`
	EventType  string `json:"event_type,omitempty"`
	CustomerID string `json:"customer_id,omitempty"`
	// ClientReferenceID is the person a Checkout session was made for; it
	// must be the customer's person.
	ClientReferenceID string `json:"client_reference_id,omitempty"`
	UserID            int64  `json:"user_id,omitempty"`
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
	if j.UserID != 0 {
		return Sync(ctx, j.UserID)
	}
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

	return svc.Store.MarkStripeEventProcessed(ctx, j.EventID, j.EventType, j.CustomerID)
}

// UpdateCustomerEmail sets the person's Stripe customer to their email,
// after they confirmed a new one (receipts and invoices go there).
type UpdateCustomerEmail struct {
	UserID int64 `json:"user_id"`
}

func (UpdateCustomerEmail) JobName() string { return "billing.customer-email" }

func (UpdateCustomerEmail) JobOptions() queue.Options {
	return queue.Options{
		Queue:   Queue,
		Tries:   6,
		Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour},
		Timeout: time.Minute,
	}
}

func (j UpdateCustomerEmail) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil
	}
	customerID, ok, err := svc.Store.BillingCustomer(ctx, j.UserID)
	if err != nil || !ok {
		return err
	}
	// The email as it is now: of two changes in a row, the later wins.
	email, err := db.Table("users").WhereEq("id", j.UserID).Value[string](ctx, "email")
	if err != nil {
		return err
	}

	return svc.Billing.Stripe.UpdateCustomerEmail(ctx, customerID, email)
}

// EmailChanged queues the update of the person's Stripe customer after
// they confirmed a new email; nothing when they have no customer.
func EmailChanged(ctx context.Context, userID int64) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil
	}
	_, ok, err := svc.Store.BillingCustomer(ctx, userID)
	if err != nil || !ok {
		return err
	}
	_, err = queue.Dispatch(ctx, UpdateCustomerEmail{UserID: userID})

	return err
}

// Sweep sizes of CheckSubscriptions.
const (
	// sweepLimit bounds each list the hourly check works through.
	sweepLimit = 500
	// sweepBudget bounds the time one check spends syncing; what is left
	// waits for the next hour, oldest first.
	sweepBudget = 8 * time.Minute
	// FullSweepEvery is how often every billing customer is synced, in
	// hourly batches.
	FullSweepEvery = 24 * time.Hour
)

// CheckSubscriptions runs hourly. It syncs the people whose paid
// subscription should have renewed or ended more than an hour ago (a lost
// webhook would leave them paid for good), processes events whose job was
// lost, re-syncs every billing customer at least once a day in batches (a
// subscription the app never heard of is caught), ends hand-set paid
// plans whose date passed, and forgets processed events after 30 days. A
// person or event that fails is counted and left alone for a while (an
// hour, doubling up to a day), and the sweep goes on with the next.
type CheckSubscriptions struct{}

func (CheckSubscriptions) JobName() string { return "billing.check" }

func (CheckSubscriptions) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Timeout: 10 * time.Minute}
}

func (CheckSubscriptions) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	now := date.Now(ctx)
	var errs []error
	if expired, err := svc.Store.ExpirePlanOverrides(ctx); err != nil {
		errs = append(errs, err)
	} else if len(expired) > 0 {
		slog.InfoContext(ctx, "Hand-set paid plans ended.", "users", expired)
	}
	if !svc.Billing.Enabled {
		return errors.Join(errs...)
	}
	deadline := time.Now().Add(sweepBudget)
	synced := map[int64]bool{}
	syncUser := func(userID int64) {
		if synced[userID] || time.Now().After(deadline) {
			return
		}
		synced[userID] = true
		if err := Sync(ctx, userID); err != nil {
			errs = append(errs, err)
			failures, nerr := svc.Store.NoteBillingSyncFailure(ctx, userID)
			slog.WarnContext(ctx, "Syncing a billing customer failed; it is tried again later.", "user", userID, "failures", failures, "error", err)
			if nerr != nil {
				errs = append(errs, nerr)
			}
		}
	}

	overdue, err := svc.Store.OverdueSubscriptions(ctx, now, time.Hour, sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	for _, userID := range overdue {
		syncUser(userID)
	}

	lost, err := svc.Store.UnprocessedStripeEvents(ctx, now.Add(-3*24*time.Hour), now.Add(-15*time.Minute), sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	for _, e := range lost {
		if time.Now().After(deadline) {
			break
		}
		if err := (SyncCustomer{EventID: e.ID, EventType: e.Type, CustomerID: e.CustomerID}).Handle(ctx); err != nil {
			errs = append(errs, err)
			if nerr := svc.Store.NoteStripeEventFailure(ctx, e.ID); nerr != nil {
				errs = append(errs, nerr)
			}
		}
	}

	// The daily sweep: a 24th of the customers each hour, at least 50,
	// least recently synced first.
	customers, err := svc.Store.CountBillingCustomers(ctx)
	if err != nil {
		errs = append(errs, err)
	}
	batch := max(50, int((customers+23)/24)+1)
	stale, err := svc.Store.UnsyncedCustomers(ctx, now.Add(-FullSweepEvery+time.Hour), now, batch)
	if err != nil {
		errs = append(errs, err)
	}
	for _, userID := range stale {
		syncUser(userID)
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
