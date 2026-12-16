package admin

import (
	"fmt"
	"strings"
	"time"

	"context"

	"go.laravel.com/config"

	"app/backups"
	"app/internal/redact"
	"app/internal/store"
	"app/moderation"
	"app/services"
)

// Warning is something that needs an admin, with the page to see it on.
// What hurts people now (stuck mail or jobs, digests, money) comes first,
// then what waits for an admin. /admin shows them; monitor:check emails
// them (docs/how-to/monitoring.md). Key names the condition, and stays
// the same while it holds, whatever the text's numbers.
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
	costsPage   = [2]string{"/admin/costs", "Open the costs"}
)

// ModelWindow is how long a provider's answer that a configured model is
// unavailable keeps its warning up.
const ModelWindow = time.Hour

// The mail rates over MailWindow above which the overview warns, once at
// least MailMinimum emails went out: mailbox providers start refusing a
// sender at about 2 % bounces and 0.1 % (Gmail: 0.3 %) complaints.
const (
	MailWindow       = 7 * 24 * time.Hour
	MailMinimum      = 100
	MaxBounceRate    = 0.02
	MaxComplaintRate = 0.001
)

// How old the newest good backup and restore test may be.
const (
	BackupMaxAge  = 26 * time.Hour
	RestoreMaxAge = 8 * 24 * time.Hour
)

// State is everything the warnings are made from.
type State struct {
	Now     time.Time
	Counts  store.AdminCounts
	Queues  []Queue
	Mail    store.MailCounts
	Backups backups.Status
	// Production: backups that aren't set up are a warning only there.
	Production bool
	// Admins counts the admins monitor:check emails, BouncedAdmins those
	// of them whose address hard-bounced.
	Admins, BouncedAdmins int
	// UnavailableModels are the tasks whose model the provider said it
	// doesn't know or serve, within ModelWindow.
	UnavailableModels []store.UnavailableModel
}

// Load reads the state the warnings need.
func Load(ctx context.Context, now time.Time) (State, error) {
	st := services.From(ctx).Store
	s := State{Now: now, Production: config.From(ctx).App.Env == config.Production}
	var err error
	if s.Counts, err = st.AdminCounts(ctx, now, monthStart(now), moderation.DecideWithin); err != nil {
		return s, err
	}
	if s.Queues, err = Queues(ctx, now); err != nil {
		return s, err
	}
	if s.Mail, err = st.MailCountsSince(ctx, now.Add(-MailWindow)); err != nil {
		return s, err
	}
	if s.Backups, err = backups.State(ctx); err != nil {
		return s, err
	}
	if s.Admins, s.BouncedAdmins, err = st.AdminReach(ctx); err != nil {
		return s, err
	}
	if s.UnavailableModels, err = st.UnavailableModels(ctx, now.Add(-ModelWindow)); err != nil {
		return s, err
	}

	return s, nil
}

// monthStart is the first day of the costs window; the warnings don't
// read the cost, but AdminCounts takes it.
func monthStart(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -29)
}

// Warnings are the things that need an admin now.
func (s State) Warnings() []Warning {
	c := s.Counts
	warnings := []Warning{}
	add := func(key string, page [2]string, text string) {
		warnings = append(warnings, Warning{Key: key, Text: text, Href: page[0], Label: page[1]})
	}
	for _, q := range s.Queues {
		if q.Late {
			add("queue-"+q.Queue, jobsPage, fmt.Sprintf("The %s queue’s oldest job has waited %s (more than %s).",
				q.Queue, Duration(q.OldestWaitSeconds), Duration(q.MaxWaitSeconds)))
		}
	}
	if c.WaitingDeletions > 0 {
		add("deletions", jobsPage, plural(c.WaitingDeletions, "account deletion has", "account deletions have")+
			" been pending for more than 24 hours. The hourly sweep tries again; the reason is in the failed jobs and the logs.")
	}
	var failed int64
	for _, q := range s.Queues {
		failed += q.Failed24h
	}
	if failed > 0 {
		add("failed-jobs", jobsPage, plural(failed, "job", "jobs")+" failed in the last 24 hours.")
	}
	warnings = append(warnings, s.modelWarnings()...)
	if c.DigestsFailed24h > 0 {
		add("digests", [2]string{}, plural(c.DigestsFailed24h, "digest", "digests")+
			" failed to send in the last 24 hours. The reasons are in digest_sends.error and the logs.")
	}
	switch {
	case s.Admins == 0:
		add("admins-unreachable", peoplePage, "No admin has a verified address, so monitor:check emails these warnings to nobody "+
			"(users:make-admin).")
	case s.BouncedAdmins == s.Admins:
		add("admins-unreachable", peoplePage, "Every admin’s address hard-bounced, so monitor:check’s emails may not arrive. "+
			"Clear the bounce on People (or bounces:forget) once an address works.")
	}
	warnings = append(warnings, s.mailWarnings()...)
	warnings = append(warnings, s.backupWarnings()...)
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

// modelTasks word the warning for a task whose model is unavailable: what
// the model is called, and what happens meanwhile.
var modelTasks = map[string][2]string{
	"signals": {"scoring", "Laya scores new items meanwhile and sends them to review. " +
		"Fix the scorer’s model in the AI config, then run scoring:backfill (docs/how-to/scoring.md)."},
	"summary": {"summary", "New items get no summary meanwhile. " +
		"Fix SUMMARY_MODEL or the AI config, then retry the failed summary jobs."},
	"agent": {"agent", "People who write to the agent are told it is unavailable. " +
		"Fix AGENT_MODEL or the AI config (docs/how-to/agent.md)."},
	"labels": {"labeller", "Labelling waits meanwhile. Fix the model in the AI config."},
	"label_translation": {"label translation", "New labels show their English title meanwhile. " +
		"Fix the model in the AI config; the daily labels:translate catches up."},
}

func (s State) modelWarnings() []Warning {
	var warnings []Warning
	var tasks []string
	byTask := map[string][]store.UnavailableModel{}
	for _, m := range s.UnavailableModels {
		if _, seen := byTask[m.Task]; !seen {
			tasks = append(tasks, m.Task)
		}
		byTask[m.Task] = append(byTask[m.Task], m)
	}
	for _, task := range tasks {
		var models []string
		var calls int64
		for _, m := range byTask[task] {
			models = append(models, m.Model)
			calls += m.Calls
		}
		name, then := "“"+task+"” task’s", "Fix the model in the AI config."
		if wording, ok := modelTasks[task]; ok {
			name, then = wording[0], wording[1]
		}
		warnings = append(warnings, Warning{Key: "model-" + task, Href: costsPage[0], Label: costsPage[1], Text: fmt.Sprintf(
			"The configured %s model is unavailable: the provider answered that it doesn’t know %s (%s in the last hour). %s",
			name, strings.Join(models, ", "), plural(calls, "call", "calls"), then)})
	}

	return warnings
}

func (s State) mailWarnings() []Warning {
	m := s.Mail
	if m.Sent < MailMinimum {
		return nil
	}
	var warnings []Warning
	rate := func(n int64) float64 { return float64(n) / float64(m.Sent) }
	if r := rate(m.Bounced); r > MaxBounceRate {
		warnings = append(warnings, Warning{Key: "mail-bounces", Text: fmt.Sprintf(
			"%.1f %% of the email of the last 7 days bounced (%d of %d; above %.0f %% providers start refusing us). "+
				"Look for a list of bad addresses or a broken sign-up form.", 100*r, m.Bounced, m.Sent, 100*MaxBounceRate)})
	}
	if r := rate(m.Complained); r > MaxComplaintRate {
		warnings = append(warnings, Warning{Key: "mail-complaints", Text: fmt.Sprintf(
			"%.2f %% of the email of the last 7 days was marked as spam (%d of %d; keep it below %.1f %%). "+
				"Check what the digest and invites send, and how often.", 100*r, m.Complained, m.Sent, 100*MaxComplaintRate)})
	}

	return warnings
}

func (s State) backupWarnings() []Warning {
	b := s.Backups
	if !b.Configured {
		if s.Production {
			return []Warning{{Key: "backups-off", Text: "Backups aren't set up: set BACKUP_BUCKET and BACKUP_AGE_RECIPIENTS (docs/how-to/backups.md)."}}
		}
		return nil
	}
	var warnings []Warning
	switch {
	case b.LastBackup != nil && b.LastBackup.OK != nil && !*b.LastBackup.OK:
		warnings = append(warnings, Warning{Key: "backup", Text: "The last backup failed (" + ago(s.Now, b.LastBackup.StartedAt) + "): " +
			errorText(b.LastBackup.Error) + " The last good one is " + since(s.Now, b.GoodBackup) + "."})
	case b.GoodBackup == nil:
		warnings = append(warnings, Warning{Key: "backup", Text: "No backup has been taken yet. The scheduler takes one nightly at 02:47 UTC; `backup:run` takes one now."})
	case s.Now.Sub(*b.GoodBackup) > BackupMaxAge:
		warnings = append(warnings, Warning{Key: "backup", Text: "The last good backup is " + since(s.Now, b.GoodBackup) +
			". Is the scheduler running?"})
	}
	if !b.CanRestore {
		return warnings
	}
	switch {
	case b.LastRestore != nil && b.LastRestore.OK != nil && !*b.LastRestore.OK:
		warnings = append(warnings, Warning{Key: "restore-test", Text: "The last restore test failed (" + ago(s.Now, b.LastRestore.StartedAt) +
			"): " + errorText(b.LastRestore.Error)})
	case b.GoodRestore == nil && b.FirstBackup != nil && s.Now.Sub(*b.FirstBackup) > RestoreMaxAge:
		warnings = append(warnings, Warning{Key: "restore-test", Text: "No restore test has passed yet, though the first backup is " +
			since(s.Now, b.FirstBackup) + ". The scheduler runs one on Sundays at 04:41 UTC; `backup:restore-test` runs one now."})
	case b.GoodRestore != nil && s.Now.Sub(*b.GoodRestore) > RestoreMaxAge:
		warnings = append(warnings, Warning{Key: "restore-test", Text: "No restore test has passed in the last 8 days (the last one passed " +
			since(s.Now, b.GoodRestore) + ")."})
	}

	return warnings
}

func errorText(e *string) string {
	if e == nil || *e == "" {
		return "no reason recorded."
	}

	return redact.Text(*e)
}

func ago(now, t time.Time) string {
	return Duration(int64(now.Sub(t).Seconds())) + " ago"
}

func since(now time.Time, t *time.Time) string {
	if t == nil {
		return "none yet"
	}

	return "from " + ago(now, *t)
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", n, many)
}
