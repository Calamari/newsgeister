// Package adminpeople lists people with their plan and subscription for
// admins: the subscription's status at Mollie, paid until, past due, a
// link to the customer in the Mollie dashboard, and how many are on the
// paid plan.
package adminpeople

import (
	"context"
	"strconv"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	internalbilling "app/internal/billing"
	"app/internal/domain"
	"app/services"
)

const pageSize = 50

type Filter struct {
	Handle string `json:"handle"`
	Paid   bool   `json:"paid"`
	// After is the id the page starts after (keyset paging, newest
	// first); empty for the first page.
	After string `json:"after"`
}

func Index(r *web.Request) *web.Response {
	q, _ := r.Query[Filter]()
	after, err := strconv.ParseInt(q.After, 10, 64)
	if err != nil || after < 0 {
		after = 0
	}
	handle := domain.NormalizeHandle(q.Handle)
	st := services.From(r).Store
	rows, err := st.BillingPeople(r, handle, q.Paid, after, pageSize+1)
	if err != nil {
		return web.Fail(err)
	}
	people := rows[:min(len(rows), pageSize)]
	// The next page starts after the last person shown.
	var next int64
	if len(rows) > pageSize {
		next = people[len(people)-1].ID
	}

	return inertia.Render("Admin/People/Index", inertia.Props{
		"people":  people,
		"after":   after,
		"next":    next,
		"handle":  handle,
		"paid":    q.Paid,
		"billing": billing.Enabled(r),
		"counts": func(ctx context.Context) (map[string]int64, error) {
			paid, all, err := st.CountPlans(ctx)
			return map[string]int64{"paid": paid, "all": all}, err
		},
		// What people paid this calendar year, and how much of it to other
		// EU countries: under the small business rule that total decides
		// when the rule stops working (docs/how-to/billing.md).
		"year": func(ctx context.Context) (map[string]any, error) {
			cfg := services.From(ctx).Billing
			y, err := st.BillingYearOf(ctx, date.Now(ctx).UTC().Year(), cfg.Tax.Rates.Abroad())
			return map[string]any{"year": y.Year, "all": y.All.Cents, "abroad": y.Abroad.Cents,
				"smallBusiness": cfg.Tax.Mode != internalbilling.TaxVAT}, err
		},
	})
}
