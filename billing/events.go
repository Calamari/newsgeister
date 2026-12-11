package billing

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/internal/billing"
	"app/services"
)

// paymentID is the shape of a Mollie payment id. Mollie's webhook posts
// nothing but an id; anything else is ignored without asking Mollie.
var paymentID = regexp.MustCompile(`^tr_[A-Za-z0-9]{1,64}$`)

// Receive takes a webhook call. Mollie signs nothing and sends only the
// payment's id, so the call is never trusted beyond that id: the job
// fetches the payment from Mollie with the app's key, and what Mollie
// answers is what counts (ADR 0008). A forged or unknown id costs one
// fetch and changes nothing.
//
// The answer is quick; the work is queued on the billing queue. Mollie
// calls again for the same payment on each change (paid, refunded,
// charged back), so a call is never done for good. While a job for the
// payment is still waiting in the database queue, it will fetch the latest
// state anyway and no second one is queued.
//
// The job is queued before the call is noted, so a noted call always has
// had a job: if queueing fails, nothing is noted and the answer makes
// Mollie call again; if noting fails, the job runs anyway. (Laravel Go's
// Dispatch queues after the commit, on the queue's own connection, so the
// two can't share a transaction.)
func Receive(ctx context.Context, id string) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled || !paymentID.MatchString(id) {
		return nil
	}
	waiting, err := jobWaiting(ctx, id)
	if err != nil {
		return err
	}
	if !waiting {
		if _, err := queue.Dispatch(ctx, SyncPayment{PaymentID: id}); err != nil {
			return err
		}
	}

	return svc.Store.RecordBillingEvent(ctx, svc.Billing.Provider.Name(), id, "payment")
}

// jobWaiting reports whether the database queue holds a job for the
// payment that hasn't started (waiting, or delayed for a retry). Other
// queues can't be asked.
func jobWaiting(ctx context.Context, id string) (bool, error) {
	cfg := config.From(ctx).Queue
	conn, ok := cfg.Connections[queue.From(ctx).DefaultConnection()]
	if !ok || conn.Driver != "database" {
		return false, nil
	}
	needle, err := json.Marshal(id)
	if err != nil {
		return false, err
	}

	return db.Table(cmp.Or(conn.Table, "jobs")).WhereEq("queue", Queue).WhereNull("reserved_at").
		WhereRaw("position(? in payload) > 0", `"payment_id":`+string(needle)).Exists(ctx)
}

var retryBackoff = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// SyncPayment is the work of a webhook call: fetch the payment from Mollie,
// find its customer's person and sync them. The person is found through
// billing_customers, which only the signed-in person's own upgrade writes;
// a call can't reach anyone else.
type SyncPayment struct {
	PaymentID string `json:"payment_id"`
}

func (SyncPayment) JobName() string { return "billing.payment" }

func (SyncPayment) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 6, Backoff: retryBackoff, Timeout: 2 * time.Minute}
}

func (j SyncPayment) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil
	}
	provider := svc.Billing.Provider
	deliveries, err := svc.Store.BillingEventDeliveries(ctx, j.PaymentID)
	if err != nil {
		return err
	}
	p, err := provider.Payment(ctx, j.PaymentID)
	switch {
	case errors.Is(err, billing.ErrNotFound):
		slog.WarnContext(ctx, "A webhook call named a payment Mollie doesn't know; it was ignored.", "payment", j.PaymentID)
	case err != nil:
		return err
	case p.CustomerID == "":
		slog.WarnContext(ctx, "A webhook call named a payment without a customer; it was ignored.", "payment", j.PaymentID)
	default:
		userID, _, ok, err := svc.Store.BillingCustomerUser(ctx, provider.Name(), p.CustomerID)
		if err != nil {
			return err
		}
		if !ok {
			// A customer made outside the app (in the dashboard, or by an
			// account whose billing was closed): nobody's plan to change.
			slog.WarnContext(ctx, "A webhook call named a payment of a customer the app doesn't know; it was ignored.",
				"payment", j.PaymentID, "customer", p.CustomerID)
			break
		}
		if p.Metadata.UserID != 0 && p.Metadata.UserID != userID {
			slog.WarnContext(ctx, "A payment's person isn't its customer's; the customer's person is synced.",
				"payment", j.PaymentID, "customer", p.CustomerID, "user", userID)
		}
		if err := Sync(ctx, userID); err != nil {
			return err
		}
	}

	return svc.Store.MarkBillingEventProcessed(ctx, provider.Name(), j.PaymentID, "payment", deliveries)
}

// SyncCustomer syncs one person: after they came back from the checkout,
// or when the upgrade found something at Mollie the stored rows may lack.
type SyncCustomer struct {
	UserID int64 `json:"user_id"`
}

func (SyncCustomer) JobName() string { return "billing.sync" }

func (SyncCustomer) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 6, Backoff: retryBackoff, Timeout: 2 * time.Minute}
}

func (j SyncCustomer) Handle(ctx context.Context) error {
	if !Enabled(ctx) {
		return nil
	}

	return Sync(ctx, j.UserID)
}

// UpdateCustomerEmail sets the person's Mollie customer to their email,
// after they confirmed a new one.
type UpdateCustomerEmail struct {
	UserID int64 `json:"user_id"`
}

func (UpdateCustomerEmail) JobName() string { return "billing.customer-email" }

func (UpdateCustomerEmail) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 6, Backoff: retryBackoff, Timeout: time.Minute}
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

	return svc.Billing.Provider.UpdateCustomerEmail(ctx, customerID, email)
}

// EmailChanged queues the update of the person's Mollie customer after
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

// CheckSubscriptions runs hourly. It syncs the people whose paid plan ran
// out (a renewal's webhook may have been lost) or whose grace ended with a
// subscription still charging (it is cancelled), processes webhook calls
// whose job was lost, re-syncs every billing customer at least once a day
// in batches (a payment the app never heard of is caught), ends hand-set
// paid plans whose date passed, and forgets processed calls after 30
// days. A person or call that fails is counted and left alone for a while
// (an hour, doubling up to a day), and the sweep goes on with the next.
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
	// The plan is worked out from its dates whenever it is read; the cached
	// users.plan is brought up to date here, asking nobody, so a person whose
	// paid period ended drops to Free on time even while Mollie fails or
	// billing is off.
	if changed, err := svc.Store.RefreshPlans(ctx); err != nil {
		errs = append(errs, err)
	} else if len(changed) > 0 {
		slog.InfoContext(ctx, "Plans changed with their dates.", "users", len(changed))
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

	due, err := svc.Store.DueBillingCustomers(ctx, now, sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	for _, userID := range due {
		syncUser(userID)
	}

	lost, err := svc.Store.UnprocessedBillingEvents(ctx, now.Add(-3*24*time.Hour), now.Add(-15*time.Minute), sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	for _, e := range lost {
		if time.Now().After(deadline) {
			break
		}
		if err := (SyncPayment{PaymentID: e.ID}).Handle(ctx); err != nil {
			errs = append(errs, err)
			if nerr := svc.Store.NoteBillingEventFailure(ctx, e.ID); nerr != nil {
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

	if _, err := svc.Store.PruneBillingEvents(ctx, now.Add(-30*24*time.Hour)); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		slog.ErrorContext(ctx, "Some billing checks failed.", "failed", len(errs), "first", errs[0])
		return errors.Join(errs...)
	}

	return nil
}
