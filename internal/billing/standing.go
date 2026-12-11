package billing

import (
	"slices"
	"strings"
	"time"
)

// Contiguous is how late a renewal or make-up payment may come and still
// continue the period before it (Mollie retries a failed payment for a few
// days; a make-up payment comes within the grace). Later payments start a
// period of their own.
const Contiguous = 45 * 24 * time.Hour

// Period is the time a payment paid for.
type Period struct {
	Start    time.Time
	End      time.Time
	Interval Interval
}

// Standing is where a person stands, from their payments and
// subscriptions.
type Standing struct {
	// PaidUntil is the end of the last period paid for; nil when nothing
	// was paid (or all was refunded or charged back).
	PaidUntil *time.Time
	// PastDueSince is when a live subscription's latest payment failed or
	// was charged back, or when a renewal that never came was due; nil
	// when nothing is owed.
	PastDueSince *time.Time
	// GraceEnds is when a past-due subscription is cancelled.
	GraceEnds *time.Time
	// Paid: the paid plan. While paid for; then while a live
	// subscription's renewal is on its way or within the grace after it
	// failed.
	Paid bool
	// PaidThrough is when Paid ends if nothing else happens: the end of the
	// paid period without a live subscription; with one, the grace after it
	// (or after the failed payment). nil when nothing was paid.
	PaidThrough *time.Time
	// Live: a subscription still charges.
	Live bool
	// CancelNow: past due beyond the grace with a live subscription; the
	// app cancels it at the provider.
	CancelNow bool
	// Periods are the periods each counted payment paid for.
	Periods map[string]Period
}

// PaymentInterval is the length of the period a payment pays for: the
// interval it was made for, else its subscription's, else a month.
func PaymentInterval(p Payment, subs map[string]Subscription) Interval {
	if p.Metadata.Interval != "" {
		return p.Metadata.Interval
	}
	if s, ok := subs[p.SubscriptionID]; ok && s.Interval != "" {
		return s.Interval
	}
	if s, ok := subs[p.Metadata.Subscription]; ok && s.Interval != "" {
		return s.Interval
	}

	return Monthly
}

// Counts reports whether a payment pays for a period: settled, and not the
// small payment that only sets up a new payment method.
func Counts(p Payment) bool {
	return p.Settled() && p.Metadata.Purpose != PurposeMethod
}

// StandingOf works out where a person stands. Payments that count are
// chained oldest first: the first starts when it was paid; a renewal or a
// make-up payment continues the period before it (so a late payment
// doesn't move the billing dates), unless it comes long after.
func StandingOf(payments []Payment, subs []Subscription, now time.Time, grace time.Duration) Standing {
	byID := map[string]Subscription{}
	for _, s := range subs {
		byID[s.ID] = s
	}
	counted := []Payment{}
	for _, p := range payments {
		if Counts(p) {
			counted = append(counted, p)
		}
	}
	slices.SortFunc(counted, func(a, b Payment) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	st := Standing{Periods: map[string]Period{}}
	var end time.Time
	for _, p := range counted {
		anchor := p.CreatedAt
		if p.PaidAt != nil {
			anchor = *p.PaidAt
		}
		start := anchor
		continues := p.SubscriptionID != "" || p.Metadata.Purpose == PurposeMakeUp
		switch {
		case !end.IsZero() && continues && p.CreatedAt.Before(end.Add(Contiguous)):
			start = end
		case !end.IsZero() && end.After(anchor):
			// A new subscription paid while a period still runs starts
			// after it.
			start = end
		}
		interval := PaymentInterval(p, byID)
		end = interval.After(start)
		st.Periods[p.ID] = Period{Start: start, End: end, Interval: interval}
	}
	if !end.IsZero() {
		st.PaidUntil = &end
	}

	live := map[string]bool{}
	for _, s := range subs {
		if s.Live() {
			live[s.ID] = true
		}
	}
	if len(live) > 0 {
		st.PastDueSince = pastDue(payments, subs, live, st.PaidUntil, now, grace)
	}
	if st.PastDueSince != nil {
		ends := st.PastDueSince.Add(grace)
		st.GraceEnds = &ends
	}
	st.Live = len(live) > 0
	if st.PaidUntil != nil {
		through := *st.PaidUntil
		if st.Live {
			// The renewal is on its way: paid for the grace after the
			// period, or after the payment that failed.
			through = st.PaidUntil.Add(grace)
			if st.GraceEnds != nil {
				through = *st.GraceEnds
				if st.PaidUntil.After(through) {
					through = *st.PaidUntil
				}
			}
		}
		st.PaidThrough = &through
	}
	st.Paid = st.PaidThrough != nil && st.PaidThrough.After(now)
	st.CancelNow = len(live) > 0 && st.GraceEnds != nil && !now.Before(*st.GraceEnds)

	return st
}

// pastDue is when the live subscriptions' payments stopped coming in: the
// latest payment for them failed or was charged back, or none came for
// longer than the grace after the paid period ended (a suspended
// subscription, a renewal stuck pending).
func pastDue(payments []Payment, subs []Subscription, live map[string]bool, paidUntil *time.Time, now time.Time, grace time.Duration) *time.Time {
	firsts := map[string]bool{}
	for _, s := range subs {
		if live[s.ID] && s.Metadata.FirstPayment != "" {
			firsts[s.Metadata.FirstPayment] = true
		}
	}
	var latest *Payment
	for i, p := range payments {
		if p.Metadata.Purpose == PurposeMethod {
			continue
		}
		if !live[p.SubscriptionID] && !live[p.Metadata.Subscription] && !firsts[p.ID] {
			continue
		}
		if latest == nil || p.CreatedAt.After(latest.CreatedAt) || (p.CreatedAt.Equal(latest.CreatedAt) && p.ID > latest.ID) {
			latest = &payments[i]
		}
	}
	if latest != nil {
		switch {
		case latest.Status.Unsettled() && latest.ChargedBack.Cents == 0:
			// On its way (a SEPA payment takes days): not owed yet.
			return nil
		case latest.ChargedBack.Cents > 0:
			at := latest.CreatedAt
			if latest.ChargedBackAt != nil {
				at = *latest.ChargedBackAt
			}
			return &at
		case latest.Status.Failed():
			at := latest.CreatedAt
			if latest.FailedAt != nil {
				at = *latest.FailedAt
			}
			return &at
		}
	}
	if paidUntil != nil && now.After(paidUntil.Add(grace)) {
		at := *paidUntil
		return &at
	}

	return nil
}
