// Package adminoverview is /admin: a tile per admin page with its headline
// number, and above them a warning for each thing that needs an admin
// now. Each warning is there while its condition holds and goes away by
// itself when it no longer does.
package adminoverview

import (
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
	"app/internal/store"
	"app/services"
)

// costDays is the costs page's window, which the cost tile repeats.
const costDays = 30

// Warning is something that needs an admin, with the page to see it on.
// What hurts people now (stuck mail or jobs, digests, money) comes first,
// then what waits for an admin.
type Warning struct {
	Key  string `json:"key"`
	Text string `json:"text"`
	// Href is the admin page to see it on; empty when there is none.
	Href string `json:"href"`
}

// Jobs are the jobs tile's numbers.
type Jobs struct {
	Waiting   int64 `json:"waiting"`
	Running   int64 `json:"running"`
	Failed24h int64 `json:"failed24h"`
}

func Index(r *web.Request) *web.Response {
	now := date.Now(r)
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(costDays - 1))
	counts, err := services.From(r).Store.AdminCounts(r, now, since)
	if err != nil {
		return web.Fail(err)
	}
	list, err := admin.Queues(r, now)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Overview", inertia.Props{
		"counts":   counts,
		"jobs":     jobs(list),
		"costDays": costDays,
		"warnings": warnings(counts, list),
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

func warnings(c store.AdminCounts, list []admin.Queue) []Warning {
	warnings := []Warning{}
	add := func(key, href, text string) {
		warnings = append(warnings, Warning{Key: key, Text: text, Href: href})
	}
	for _, q := range list {
		if q.Late {
			add("queue-"+q.Queue, "/admin/jobs", fmt.Sprintf("The %s queue’s oldest job has waited %s (more than %s).",
				q.Queue, admin.Duration(q.OldestWaitSeconds), admin.Duration(q.MaxWaitSeconds)))
		}
	}
	if n := jobs(list).Failed24h; n > 0 {
		add("failed-jobs", "/admin/jobs", plural(n, "job", "jobs")+" failed in the last 24 hours.")
	}
	if c.DigestsFailedToday > 0 {
		add("digests", "", plural(c.DigestsFailedToday, "digest", "digests")+
			" failed to send today (UTC). The reasons are in digest_sends.error and the logs.")
	}
	if c.FailedRefunds > 0 {
		add("refunds", "/admin/people", plural(c.FailedRefunds, "refund", "refunds")+
			" of a duplicate payment failed at Mollie; the hourly check tries again.")
	}
	if c.DuplicateSubscriptions > 0 {
		add("duplicates", "/admin/people", plural(c.DuplicateSubscriptions, "duplicate subscription", "duplicate subscriptions")+
			" flagged in the last 7 days.")
	}
	if c.FailingSources > 0 {
		add("sources", "/admin/sources", plural(c.FailingSources, "source is", "sources are")+" failing.")
	}
	if c.OpenReports > 0 {
		add("reports", "/admin/reports", plural(c.OpenReports, "report is", "reports are")+" open.")
	}

	return warnings
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", n, many)
}
