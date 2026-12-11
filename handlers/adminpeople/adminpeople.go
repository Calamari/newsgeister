// Package adminpeople lists people with their plan and subscription for
// admins: the Stripe status, a link to the customer in the Stripe
// dashboard, and how many are on the paid plan.
package adminpeople

import (
	"context"
	"strconv"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	"app/internal/domain"
	"app/internal/store"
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

// Person is a row of the list.
type Person struct {
	store.BillingPerson
	DashboardURL string `json:"dashboardUrl"`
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
	people := make([]Person, 0, min(len(rows), pageSize))
	for _, p := range rows[:min(len(rows), pageSize)] {
		people = append(people, Person{BillingPerson: p, DashboardURL: billing.CustomerDashboardURL(r, p.CustomerID)})
	}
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
	})
}
