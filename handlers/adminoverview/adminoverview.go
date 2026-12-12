// Package adminoverview is /admin: a tile per admin page with its headline
// number, and above them a warning for each thing that needs an admin
// now. Each warning is there while its condition holds and goes away by
// itself when it no longer does.
package adminoverview

import (
	"context"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
	"app/services"
)

// costDays is the costs page's window, which the cost tile repeats.
const costDays = 30

// costTTL is how long the cost tile's sum is kept: it adds up every
// model call of 30 days, too many to read on each visit, and a minute
// late is soon enough for a headline number (the costs page is exact).
const costTTL = time.Minute

// Jobs are the jobs tile's numbers.
type Jobs struct {
	Waiting   int64 `json:"waiting"`
	Running   int64 `json:"running"`
	Failed24h int64 `json:"failed24h"`
}

func Index(r *web.Request) *web.Response {
	now := date.Now(r)
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(costDays - 1))
	st := services.From(r).Store
	state, err := admin.Load(r, now)
	if err != nil {
		return web.Fail(err)
	}
	counts := state.Counts
	counts.Cost, err = cache.Remember(r, "admin:ai-cost:"+since.Format(time.DateOnly), costTTL, func(ctx context.Context) (float64, error) {
		return st.AICost(ctx, since)
	})
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Overview", inertia.Props{
		"counts":   counts,
		"jobs":     jobs(state.Queues),
		"costDays": costDays,
		"warnings": state.Warnings(),
	})
}

func jobs(list []admin.Queue) Jobs {
	var j Jobs
	for _, q := range list {
		j.Waiting += q.Waiting
		j.Running += q.Running
		j.Failed24h += q.Failed24h
	}

	return j
}
