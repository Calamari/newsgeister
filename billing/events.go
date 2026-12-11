package billing

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/internal/billing"
	"app/internal/domain"
	"app/services"
)

// paymentID is the shape of a Mollie payment id. Mollie's webhook posts
// nothing but an id; anything else is ignored without asking Mollie.
var paymentID = regexp.MustCompile(`^tr_[A-Za-z0-9]{1,64}$`)

// Receive takes a webhook call. Mollie signs nothing and sends only the
// payment's id, so the call is never trusted beyond that id: the job
// fetches the payment from Mollie with the app's key, and what Mollie
// answers is what counts (ADR 0008). A forged or unknown id costs one
// fetch and changes nothing; an id Mollie didn't know is not asked about
// again for ten minutes.
//
// The answer is quick; the work is queued on the billing queue. Mollie
// calls again for the same payment on each change (paid, refunded,
// charged back), so a call is never done for good. While a job for the
// payment is queued and hasn't started, it will fetch the latest state
// anyway and no second one is queued: billing_events.queued_at says so,
// one indexed row (store.QueueBillingEvent). The call is noted before the
// job is queued; if queueing fails, the note is taken back and the answer
// makes Mollie call again, and a job noted but lost is queued again after
// a quarter of an hour (by the next call or the hourly check).
func Receive(ctx context.Context, id string) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled || !paymentID.MatchString(id) {
		return nil
	}
	queued, err := svc.Store.QueueBillingEvent(ctx, svc.Billing.Provider.Name(), id, "payment")
	if err != nil || !queued {
		return err
	}
	if _, err := queue.Dispatch(ctx, SyncPayment{PaymentID: id}); err != nil {
		return errors.Join(err, svc.Store.UnqueueBillingEvent(ctx, id))
	}

	return nil
}

var retryBackoff = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// unknownFor is how long an id Mollie doesn't know is not asked about
// again.
const unknownFor = 10 * time.Minute

// SyncPayment is the work of a webhook call: fetch the payment from Mollie,
// find its customer's person and sync them. The person is found through
// billing_customers, which only the signed-in person's own upgrade writes;
// a call can't reach anyone else. A payment of a closed account's customer
// is gone through for refunds instead (closedSync).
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
	// Started: a call from now on queues another job.
	if err := svc.Store.UnqueueBillingEvent(ctx, j.PaymentID); err != nil {
		return err
	}
	deliveries, err := svc.Store.BillingEventDeliveries(ctx, j.PaymentID)
	if err != nil {
		return err
	}
	p, err := provider.Payment(ctx, j.PaymentID)
	switch {
	case errors.Is(err, billing.ErrNotFound):
		slog.WarnContext(ctx, "A webhook call named a payment Mollie doesn't know; it was ignored.", "payment", j.PaymentID)
		if err := svc.Store.NoteUnknownBillingEvent(ctx, provider.Name(), j.PaymentID, "payment", date.Now(ctx).Add(unknownFor)); err != nil {
			return err
		}
	case err != nil:
		return err
	case p.CustomerID == "":
		slog.WarnContext(ctx, "A webhook call named a payment without a customer; it was ignored.", "payment", j.PaymentID)
	default:
		userID, closed, ok, err := svc.Store.BillingCustomerUser(ctx, provider.Name(), p.CustomerID)
		if err != nil {
			return err
		}
		switch {
		case !ok:
			// A customer made outside the app (in the dashboard).
			slog.WarnContext(ctx, "A webhook call named a payment of a customer the app doesn't know; it was ignored.",
				"payment", j.PaymentID, "customer", p.CustomerID)
		case closed:
			if err := closedSync(ctx, provider, p.CustomerID); err != nil {
				return err
			}
		default:
			if p.Metadata.UserID != 0 && p.Metadata.UserID != userID {
				slog.WarnContext(ctx, "A payment's person isn't its customer's; the customer's person is synced.",
					"payment", j.PaymentID, "customer", p.CustomerID, "user", userID)
			}
			if err := Sync(ctx, userID); err != nil {
				return err
			}
		}
	}

	return svc.Store.MarkBillingEventProcessed(ctx, provider.Name(), j.PaymentID, "payment", deliveries)
}

// SyncClosed goes through a closed account's customer at Mollie
// (closedSync), when CloseAccount couldn't.
type SyncClosed struct {
	CustomerID string `json:"customer_id"`
}

func (SyncClosed) JobName() string { return "billing.closed" }

func (SyncClosed) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 6, Backoff: retryBackoff, Timeout: 2 * time.Minute}
}

func (j SyncClosed) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil
	}

	return closedSync(ctx, svc.Billing.Provider, j.CustomerID)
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
// after they confirmed a new one. The customer is marked behind first
// (email_sync_needed); the job clears the mark before it reads the email
// and sets it again if Mollie fails, so the hourly check catches a change
// whose retries all failed.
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
	if err := svc.Store.NeedEmailSync(ctx, j.UserID, false); err != nil {
		return err
	}
	// The email as it is now: of two changes in a row, the later wins.
	email, err := db.Table("users").WhereEq("id", j.UserID).Value[string](ctx, "email")
	if err == nil {
		err = svc.Billing.Provider.UpdateCustomerEmail(ctx, customerID, email)
	}
	if err != nil {
		return errors.Join(err, svc.Store.NeedEmailSync(ctx, j.UserID, true))
	}

	return nil
}

// EmailChanged marks the person's Mollie customer as behind their email
// and queues the update, after they confirmed a new one; nothing when they
// have no customer. With billing off, the mark waits for billing to be on.
func EmailChanged(ctx context.Context, userID int64) error {
	svc := services.From(ctx)
	_, ok, err := svc.Store.BillingCustomer(ctx, userID)
	if err != nil || !ok {
		return err
	}
	if err := svc.Store.NeedEmailSync(ctx, userID, true); err != nil || !svc.Billing.Enabled {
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

// CheckSubscriptions runs hourly. First, asking nobody, it brings the
// cached plans up to date with their dates and ends hand-set paid plans
// whose date passed; this runs with billing off too. Then it syncs the
// people whose paid period ran out (a renewal's webhook may have been
// lost) or whose grace ended with a subscription still charging (it is
// cancelled), processes webhook calls whose job was lost, re-syncs every
// billing customer at least once a day in batches (a payment the app
// never heard of is caught), goes through closed accounts' customers (a
// payment after closing is refunded, a failed refund tried again),
// updates customers whose email is behind, queues receipt mails that
// weren't, and forgets processed calls after 30 days and customers that
// never got to a checkout.
//
// A person, call or customer that fails is logged, counted and left alone
// for a while (an hour, doubling up to a day); the sweep goes on with the
// next and still succeeds. Only a list that can't be read fails the job,
// which isn't retried (the next hour runs anyway), so failed_jobs doesn't
// grow hourly during a partial outage.
type CheckSubscriptions struct{}

func (CheckSubscriptions) JobName() string { return "billing.check" }

func (CheckSubscriptions) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 1, Timeout: 10 * time.Minute}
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
	// users.plan is brought up to date here, so a person whose paid period
	// ended drops to Free on time even while Mollie fails or billing is off.
	if changed, err := svc.Store.RefreshPlans(ctx); err != nil {
		errs = append(errs, err)
	} else if len(changed) > 0 {
		slog.InfoContext(ctx, "Plans changed with their dates.", "users", len(changed))
	}
	if !svc.Billing.Enabled {
		return errors.Join(errs...)
	}
	deadline := time.Now().Add(sweepBudget)
	failures := 0
	failed := func(what string, err error, args ...any) {
		failures++
		slog.WarnContext(ctx, what+"; it is tried again later.", append(args, "error", err)...)
	}
	synced := map[int64]bool{}
	syncUser := func(userID int64) {
		if synced[userID] || time.Now().After(deadline) {
			return
		}
		synced[userID] = true
		if err := Sync(ctx, userID); err != nil {
			n, nerr := svc.Store.NoteBillingSyncFailure(ctx, userID)
			failed("Syncing a billing customer failed", errors.Join(err, nerr), "user", userID, "failures", n)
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
			failed("Processing a webhook call failed", errors.Join(err, svc.Store.NoteBillingEventFailure(ctx, e.ID)), "payment", e.ID)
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

	closed, err := svc.Store.ClosedCustomersDue(ctx, now, sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	provider := svc.Billing.Provider
	for _, customerID := range closed {
		if time.Now().After(deadline) {
			break
		}
		if err := closedSync(ctx, provider, customerID); err != nil {
			failed("Going through a closed account's customer failed", errors.Join(err,
				svc.Store.NoteClosedSyncFailure(ctx, provider.Name(), customerID)), "customer", customerID)
		}
	}

	behind, err := svc.Store.EmailSyncsNeeded(ctx, sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	for _, userID := range behind {
		if time.Now().After(deadline) {
			break
		}
		if err := (UpdateCustomerEmail{UserID: userID}).Handle(ctx); err != nil {
			failed("Updating a Mollie customer's email failed", err, "user", userID)
		}
	}

	unmailed, err := svc.Store.UnmailedReceipts(ctx, now.Add(-10*time.Minute), sweepLimit)
	if err != nil {
		errs = append(errs, err)
	}
	if err := sendReceipts(ctx, unmailed); err != nil {
		failed("Queueing receipt mails failed", err, "receipts", len(unmailed))
	}

	if _, err := svc.Store.PruneBillingEvents(ctx, now.Add(-domain.RetainBillingEvents)); err != nil {
		errs = append(errs, err)
	}
	if _, err := svc.Store.PruneUnusedBillingCustomers(ctx, now.Add(-24*time.Hour)); err != nil {
		errs = append(errs, err)
	}
	if failures > 0 {
		slog.WarnContext(ctx, "Some billing checks failed and are tried again later.", "failed", failures)
	}
	if len(errs) > 0 {
		slog.ErrorContext(ctx, "Some billing lists couldn't be read.", "failed", len(errs), "first", errs[0])
		return errors.Join(errs...)
	}

	return nil
}
