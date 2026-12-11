// Package adminoverview is /admin: a tile per admin page with its headline
// number, and above them a warning for each thing that needs an admin
// now. Each warning is there while its condition holds and goes away by
// itself when it no longer does.
package adminoverview

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/admin"
	"app/internal/store"
	"app/moderation"
	"app/services"
)

// costDays is the costs page's window, which the cost tile repeats.
const costDays = 30

// costTTL is how long the cost tile's sum is kept: it adds up every
// model call of 30 days, too many to read on each visit, and a minute
// late is soon enough for a headline number (the costs page is exact).
const costTTL = time.Minute

// Warning is something that needs an admin, with the page to see it on.
// What hurts people now (stuck mail or jobs, digests, money) comes first,
// then what waits for an admin.
type Warning struct {
	Key  string `json:"key"`
	Text string `json:"text"`
	// Href is the admin page to see it on, empty when there is none, and
	// Label the link's text, which says where it goes.
	Href  string `json:"href"`
	Label string `json:"label"`
}

// The admin pages a warning links to, with the link's text.
var (
	jobsPage    = [2]string{"/admin/jobs", "Open the jobs"}
	peoplePage  = [2]string{"/admin/people", "Open the people"}
	sourcesPage = [2]string{"/admin/sources", "Open the sources"}
	reportsPage = [2]string{"/admin/reports", "Open the reports"}
)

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
	counts, err := st.AdminCounts(r, now, since, moderation.DecideWithin)
	if err != nil {
		return web.Fail(err)
	}
	counts.Cost, err = cache.Remember(r, "admin:ai-cost:"+since.Format(time.DateOnly), costTTL, func(ctx context.Context) (float64, error) {
		return st.AICost(ctx, since)
	})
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
	add := func(key string, page [2]string, text string) {
		warnings = append(warnings, Warning{Key: key, Text: text, Href: page[0], Label: page[1]})
	}
	for _, q := range list {
		if q.Late {
			add("queue-"+q.Queue, jobsPage, fmt.Sprintf("The %s queue’s oldest job has waited %s (more than %s).",
				q.Queue, admin.Duration(q.OldestWaitSeconds), admin.Duration(q.MaxWaitSeconds)))
		}
	}
	if c.WaitingDeletions > 0 {
		add("deletions", jobsPage, plural(c.WaitingDeletions, "account deletion has", "account deletions have")+
			" been pending for more than 24 hours. The hourly sweep tries again; the reason is in the failed jobs and the logs.")
	}
	if n := jobs(list).Failed24h; n > 0 {
		add("failed-jobs", jobsPage, plural(n, "job", "jobs")+" failed in the last 24 hours.")
	}
	if c.DigestsFailed24h > 0 {
		add("digests", [2]string{}, plural(c.DigestsFailed24h, "digest", "digests")+
			" failed to send in the last 24 hours. The reasons are in digest_sends.error and the logs.")
	}
	if c.FailedRefunds > 0 {
		add("refunds", peoplePage, plural(c.FailedRefunds, "refund", "refunds")+
			" of a duplicate payment failed at Mollie; the hourly check tries again.")
	}
	if c.DuplicateSubscriptions > 0 {
		add("duplicates", peoplePage, plural(c.DuplicateSubscriptions, "duplicate subscription", "duplicate subscriptions")+
			" flagged in the last 7 days.")
	}
	if c.FailingSources > 0 {
		add("sources", sourcesPage, plural(c.FailingSources, "source is", "sources are")+" failing.")
	}
	if c.OpenReports > 0 {
		text := plural(c.OpenReports, "report is", "reports are") + " open."
		if c.LateReports > 0 {
			text = fmt.Sprintf("%s open, %d of them for more than %d days.", plural(c.OpenReports, "report is", "reports are"),
				c.LateReports, int(moderation.DecideWithin.Hours()/24))
		}
		add("reports", reportsPage, text)
	}

	return warnings
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", n, many)
}
