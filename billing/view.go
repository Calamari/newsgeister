package billing

import (
	"context"
	"time"

	"go.laravel.com/date"

	"app/internal/billing"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/services"
)

// SubscriptionView is the person's subscription as Settings and the
// cancel page show it.
type SubscriptionView struct {
	// Status is Mollie's: active, pending (starts later), canceled
	// (a suspended one is ended like a cancelled one).
	Status   string `json:"status"`
	Live     bool   `json:"live"`
	Interval string `json:"interval"`
	// Amount is what each period costs (the price when it was made).
	Amount *Price `json:"amount"`
	// PaidUntil is the end of the period paid for.
	PaidUntil       *time.Time `json:"paidUntil"`
	NextPaymentDate *time.Time `json:"nextPaymentDate"`
	// Cancelled: nothing more is charged; the paid plan runs until
	// PaidUntil. CanKeep: it can still be taken back.
	Cancelled bool `json:"cancelled"`
	CanKeep   bool `json:"canKeep"`
	// PastDue: a payment failed or was charged back; the plan stays paid
	// until GraceEnds, when the subscription is cancelled unless the
	// person pays with a new method.
	PastDue   bool       `json:"pastDue"`
	GraceEnds *time.Time `json:"graceEnds"`
	// PaymentMethod describes the mandate: "Visa ••4242", "SEPA DE…1234".
	PaymentMethod string `json:"paymentMethod"`
	// CanSwitch: monthly and yearly can be swapped (live, nothing owed).
	CanSwitch bool `json:"canSwitch"`
	// CanChangeMethod: the payment method can be changed (live), also
	// while a payment is owed, when the checkout takes it.
	CanChangeMethod bool `json:"canChangeMethod"`
	// MethodInvalid: the bank revoked the payment method; the next payment
	// fails unless it is changed.
	MethodInvalid bool `json:"methodInvalid"`
	// PaidAhead: the period paid for still runs (the cancel page promises
	// the plan until PaidUntil only then).
	PaidAhead bool `json:"paidAhead"`
}

// ReceiptView is a receipt in Settings.
type ReceiptView struct {
	Number string    `json:"number"`
	PaidAt time.Time `json:"paidAt"`
	Amount string    `json:"amount"`
	Tax    string    `json:"tax"`
	Rate   string    `json:"rate"`
	// SmallBusiness: no VAT charged (§ 19 UStG); Tax and Rate are empty.
	SmallBusiness bool      `json:"smallBusiness"`
	Country       string    `json:"country"`
	PeriodStart   time.Time `json:"periodStart"`
	PeriodEnd     time.Time `json:"periodEnd"`
	// ChargedBack: the bank took the payment back, so the period wasn't
	// paid for after all; Refunded: some or all of it was refunded.
	ChargedBack bool `json:"chargedBack"`
	Refunded    bool `json:"refunded"`
}

// View is the billing part of Settings.
type View struct {
	// Enabled: billing is set up; without it the Upgrade button says
	// "Coming soon".
	Enabled bool `json:"enabled"`
	// Prices come from the configuration.
	Prices Prices `json:"prices"`
	// SmallBusiness: the small business rule applies (BILLING_TAX_MODE),
	// so prices don't mention VAT.
	SmallBusiness bool `json:"smallBusiness"`
	// Subscription is the person's subscription while it charges or a
	// paid period runs; nil otherwise.
	Subscription *SubscriptionView `json:"subscription"`
	// Pending: a first payment is being processed.
	Pending bool `json:"pending"`
	// LastCheckout is the status at Mollie of the checkout the person was
	// last sent to (open, pending, paid, canceled, expired, failed; "open"
	// until a sync has read it, "" without one).
	LastCheckout string `json:"lastCheckout"`
	// CanUpgrade: the Upgrade buttons show. Not while the person is on the
	// paid plan, has a subscription that still charges, or a payment is
	// being processed.
	CanUpgrade bool `json:"canUpgrade"`
	// Receipts are the person's receipts, newest first.
	Receipts []ReceiptView `json:"receipts"`
	// EndedByBank: the person's subscription ended on Mollie's side (the
	// bank declined its payments, or the mandate was revoked) in the last
	// 90 days, and nothing charges now: Settings says so calmly.
	EndedByBank bool `json:"endedByBank"`
}

// endedByBankShown is how long Settings mentions a subscription Mollie
// ended.
const endedByBankShown = 90 * 24 * time.Hour

// receiptsShown bounds the receipts listed in Settings.
const receiptsShown = 50

// CurrentView returns the person's subscription as Settings shows it, from
// the stored rows; nil without one.
func CurrentView(ctx context.Context, userID int64) (*SubscriptionView, error) {
	st := services.From(ctx).Store
	acct, ok, err := st.BillingAccountOf(ctx, userID)
	if err != nil || !ok {
		return nil, err
	}
	subs, err := st.BillingSubscriptions(ctx, userID)
	if err != nil || len(subs) == 0 {
		return nil, err
	}
	now := date.Now(ctx)
	sub := subs[0]
	paidAhead := acct.PaidUntil != nil && acct.PaidUntil.After(now)
	if !sub.Live() && !paidAhead {
		return nil, nil
	}
	v := &SubscriptionView{
		Status: string(sub.Status), Live: sub.Live(), Interval: FormInterval(sub.Interval), Amount: priceOf(sub.Amount),
		PaidUntil: acct.PaidUntil, PaymentMethod: acct.PaymentMethod,
		PastDue: sub.Live() && acct.PastDueSince != nil, GraceEnds: acct.GraceEnds,
	}
	if sub.Live() {
		v.NextPaymentDate = sub.NextPaymentDate
	}
	v.Cancelled = !sub.Live()
	v.PaidAhead = paidAhead
	v.CanKeep = v.Cancelled && paidAhead && sub.EndedBy != ""
	v.CanSwitch = sub.Live() && !v.PastDue && paidAhead
	v.CanChangeMethod = sub.Live()
	v.MethodInvalid = sub.Live() && acct.MandateInvalid
	if !v.PastDue {
		v.GraceEnds = nil
	}

	return v, nil
}

// ViewFor returns the billing part of Settings for the person.
func ViewFor(ctx context.Context, user *models.User) (View, error) {
	svc := services.From(ctx)
	v := View{Enabled: svc.Billing.Enabled, Receipts: []ReceiptView{}, SmallBusiness: svc.Billing.Tax.Mode != billing.TaxVAT}
	receipts, err := svc.Store.BillingReceipts(ctx, user.ID, receiptsShown)
	if err != nil {
		return v, err
	}
	for _, r := range receipts {
		v.Receipts = append(v.Receipts, receiptView(ctx, r))
	}
	if !v.Enabled {
		return v, nil
	}
	if v.Subscription, err = CurrentView(ctx, user.ID); err != nil {
		return v, err
	}
	if v.Subscription == nil || !v.Subscription.Live {
		subs, err := svc.Store.BillingSubscriptions(ctx, user.ID)
		if err != nil {
			return v, err
		}
		if len(subs) > 0 && !subs[0].Live() && subs[0].EndedBy == "" && subs[0].CanceledAt != nil &&
			date.Now(ctx).Sub(*subs[0].CanceledAt) < endedByBankShown {
			v.EndedByBank = true
		}
	}
	state, err := svc.Store.BillingStateOf(ctx, user.ID)
	if err != nil {
		return v, err
	}
	v.Pending = state.Pending && !state.Live
	v.LastCheckout = state.LastCheckout
	v.CanUpgrade = user.CurrentPlan(ctx) != domain.PlanPaid && !state.Live && !state.Pending
	v.Prices = ReadPrices(ctx)

	return v, nil
}

func receiptView(ctx context.Context, r store.Receipt) ReceiptView {
	v := ReceiptView{
		Number: ReceiptNumber(ctx, r.Number), PaidAt: r.PaidAt, Amount: r.Amount.String(), Country: r.Country,
		PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd, SmallBusiness: r.TaxMode == billing.TaxSmallBusiness,
		ChargedBack: r.ChargedBack.Cents > 0, Refunded: r.Refunded.Cents > 0,
	}
	if !v.SmallBusiness {
		v.Tax, v.Rate = r.Tax.String(), billing.FormatRate(r.RateBasisPoints)
	}

	return v
}

// CanUpgrade reports whether the Upgrade buttons show for the person (see
// View.CanUpgrade). With billing off they show "Coming soon" to everyone
// on the free plan.
func CanUpgrade(ctx context.Context, user *models.User) (bool, error) {
	if user.CurrentPlan(ctx) == domain.PlanPaid {
		return false, nil
	}
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return true, nil
	}
	state, err := svc.Store.BillingStateOf(ctx, user.ID)

	return !state.Live && !state.Pending, err
}

// CheckoutReturned notes that the person came back from Mollie's checkout,
// so the Upgrade buttons wait for the payment, and queues a sync of them:
// the webhook may come later (or, in development, not reach the app).
// Once per checkout: the page strips ?payment=return after the first
// load, and its polling (or a reload) reads the stored rows only.
func CheckoutReturned(ctx context.Context, user *models.User) error {
	svc := services.From(ctx)
	if !svc.Billing.Enabled {
		return nil
	}
	first, err := svc.Store.NoteCheckoutReturnOnce(ctx, user.ID)
	if err != nil || !first {
		return err
	}
	storeNow(ctx, user.ID)

	return nil
}
