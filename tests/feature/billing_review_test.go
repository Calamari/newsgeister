package feature_test

// Regression tests for the findings of the Mollie review (phase 6), each
// named for what must hold.

import (
	"testing"
	"time"

	"go.laravel.com/date"

	"app/billing"
	"app/internal/billing/molliefake"
	"app/internal/domain"
	"app/tests"
)

// M-A: the plan ends when the paid period does, even while every sync of
// the person fails (a customer deleted in the dashboard, an outage).
func TestThePlanEndsOnTimeWhileMollieFails(t *testing.T) {
	f, env := fakeMollie(t)
	client := tests.New(t, env)
	clockOf(f, client)
	mara := person(t, client, "mara")
	subscribe(t, client, f, mara, billing.Monthly, molliefake.How{})
	client.ActingAs(&mara).Post("/billing/cancel", nil).AssertRedirect("/settings")
	paidThrough := count(t, client.Context(), `select extract(epoch from plan_paid_through)::int from users where id = $1`, mara.ID)
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Fatal("cancelling ended the paid period at once")
	}
	f.FailNextOn("GET /v2/customers/", 1_000_000)
	client.TravelTo(time.Unix(int64(paidThrough), 0).Add(-time.Minute))
	if planOf(t, client, mara.ID) != domain.PlanPaid {
		t.Error("the plan ended before the paid period did")
	}
	client.Travel(2 * time.Minute)
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("the paid period ended and every sync failed: the person must be on Free all the same")
	}
	client.Attempt(billing.CheckSubscriptions{})
	if cached := count(t, client.Context(), `select count(*) from users where id = $1 and plan = 'free'`, mara.ID); cached != 1 {
		t.Error("the hourly check didn't bring the cached plan up to date while Mollie failed")
	}
}

// M-A: billing switched off after launch: people keep Paid until what they
// paid for runs out, then drop to Free; the hourly check updates the cache
// without asking anyone.
func TestThePlanEndsOnTimeWithBillingSwitchedOff(t *testing.T) {
	client := tests.New(t)
	now := date.Now(client.Context())
	mara, lea := person(t, client, "mara"), person(t, client, "lea")
	exec(t, client.Context(), `update users set plan = 'paid', plan_paid_through = $2 where id = $1`, mara.ID, now.Add(-40*24*time.Hour))
	exec(t, client.Context(), `update users set plan = 'paid', plan_paid_through = $2 where id = $1`, lea.ID, now.Add(10*24*time.Hour))
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if planOf(t, client, mara.ID) != domain.PlanFree {
		t.Error("billing off: the paid period ended 40 days ago and the person is still Paid")
	}
	if planOf(t, client, lea.ID) != domain.PlanPaid {
		t.Error("billing off: a person in a paid period lost the paid plan")
	}
	if n := count(t, client.Context(), `select count(*) from users where id = $1 and plan = 'free'`, mara.ID); n != 1 {
		t.Error("the hourly check didn't update the cached plan with billing off")
	}
	client.Travel(11 * 24 * time.Hour)
	if planOf(t, client, lea.ID) != domain.PlanFree {
		t.Error("billing off: the paid period ended and the person is still Paid")
	}
	client.Attempt(billing.CheckSubscriptions{}).AssertSucceeded()
	if n := count(t, client.Context(), `select count(*) from users where plan = 'paid'`); n != 0 {
		t.Errorf("%d cached paid plans after every paid period ended", n)
	}
}
