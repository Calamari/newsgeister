// Package monitoring watches the running app: monitor:check emails the
// admins the /admin warnings (Check), the metrics endpoint serves the
// Prometheus metrics (Serve, Requests, Database), and error tracking
// sends errors to a Sentry-compatible service when SENTRY_DSN is set
// (Tracking). docs/how-to/monitoring.md.
package monitoring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"

	"app/admin"
	"app/notices"
)

// AlertEvery is how often one warning may email the admins.
const AlertEvery = time.Hour

// Alert is the email monitor:check sends: a warning started, or cleared.
type Alert struct{ notices.Email }

type alertRow struct {
	Key    string `db:"key"`
	Active bool   `db:"active"`
}

// recipient is what one admin was sent about one warning.
type recipient struct {
	Key             string     `db:"key"`
	UserID          int64      `db:"user_id"`
	NotifiedAt      *time.Time `db:"notified_at"`
	EpisodeNotified bool       `db:"episode_notified"`
}

type adminRow struct {
	ID      int64  `db:"id"`
	Email   string `db:"email"`
	Handle  string `db:"handle"`
	Bounced bool   `db:"bounced"`
}

// Result is what one check found and sent.
type Result struct {
	// Active counts the warnings that hold now; Started and Cleared the
	// emails about them sent (one per admin and warning).
	Active, Started, Cleared int
}

// Check compares the /admin warnings with those it saw last time and
// emails each admin when one starts (at most once an hour per warning:
// one that clears and comes back within the hour is mailed when the hour
// is up, if it is still there) and when one they were mailed about
// clears. What each admin was sent is kept per admin, so an email that
// fails for one admin is tried again on the next check for that admin
// only. The email goes out directly, not through the mail queue, since a
// stuck queue is one of the things it reports, and it goes even to an
// address that bounced.
func Check(ctx context.Context) (Result, error) {
	var res Result
	now := date.Now(ctx).UTC()
	state, err := admin.Load(ctx, now)
	if err != nil {
		return res, err
	}
	warnings := state.Warnings()
	res.Active = len(warnings)
	rows, err := db.Select[alertRow](ctx, `select key, active from monitor_alerts`)
	if err != nil {
		return res, err
	}
	known := map[string]alertRow{}
	for _, r := range rows {
		known[r.Key] = r
	}
	admins, err := db.Select[adminRow](ctx, `
		select u.id, u.email, u.handle::text as handle, exists (
			select 1 from email_bounces b where b.email_hmac = u.email_hmac and b.kind = 'bounce') as bounced
		from users u
		where u.is_admin and u.email_verified_at is not null and u.deletion_requested_at is null order by u.id`)
	if err != nil {
		return res, err
	}
	if len(warnings) > 0 {
		unreachable(ctx, admins, len(warnings))
	}
	sent, err := db.Select[recipient](ctx, `select key, user_id, notified_at, episode_notified from monitor_alert_recipients`)
	if err != nil {
		return res, err
	}
	was := map[[2]any]recipient{}
	for _, r := range sent {
		was[[2]any{r.Key, r.UserID}] = r
	}

	var errs []error
	current := map[string]bool{}
	for _, w := range warnings {
		current[w.Key] = true
		row, seen := known[w.Key]
		if !seen || !row.Active {
			// A new episode: every admin is told about it.
			if _, err := db.Exec(ctx, `
				insert into monitor_alerts (key, text, active, since) values ($1, $2, true, $3)
				on conflict (key) do update set text = excluded.text, active = true, since = excluded.since`,
				w.Key, w.Text, now); err != nil {
				return res, err
			}
			if _, err := db.Exec(ctx, `update monitor_alert_recipients set episode_notified = false where key = $1`, w.Key); err != nil {
				return res, err
			}
		} else if _, err := db.Exec(ctx, `update monitor_alerts set text = $2 where key = $1`, w.Key, w.Text); err != nil {
			return res, err
		}
		for _, a := range admins {
			r := was[[2]any{w.Key, a.ID}]
			if seen && row.Active && r.EpisodeNotified {
				continue
			}
			if r.NotifiedAt != nil && now.Sub(r.NotifiedAt.UTC()) < AlertEvery {
				continue
			}
			if err := send(ctx, a, started(ctx, w)); err != nil {
				errs = append(errs, err)
				continue
			}
			res.Started++
			if _, err := db.Exec(ctx, `
				insert into monitor_alert_recipients (key, user_id, notified_at, episode_notified) values ($1, $2, $3, true)
				on conflict (key, user_id) do update set notified_at = excluded.notified_at, episode_notified = true`,
				w.Key, a.ID, now); err != nil {
				return res, err
			}
		}
	}
	for _, row := range rows {
		if !row.Active || current[row.Key] {
			continue
		}
		if _, err := db.Exec(ctx, `update monitor_alerts set active = false, cleared_at = $2 where key = $1`, row.Key, now); err != nil {
			return res, err
		}
	}
	// The admins told about a warning that has cleared since, also one
	// whose cleared email failed last time.
	for _, a := range admins {
		for _, r := range sent {
			if r.UserID != a.ID || !r.EpisodeNotified || current[r.Key] {
				continue
			}
			text, err := db.SelectOne[string](ctx, `select text from monitor_alerts where key = $1`, r.Key)
			if err != nil {
				return res, err
			}
			if err := send(ctx, a, cleared(ctx, admin.Warning{Key: r.Key, Text: text})); err != nil {
				errs = append(errs, err)
				continue
			}
			res.Cleared++
			if _, err := db.Exec(ctx, `update monitor_alert_recipients set episode_notified = false where key = $1 and user_id = $2`,
				r.Key, a.ID); err != nil {
				return res, err
			}
		}
	}

	return res, errors.Join(errs...)
}

// unreachable logs, as an error, when the warnings can't reach any admin:
// there is none, or every admin's address hard-bounced (the emails go out
// all the same). /admin shows the same (admin.State.Admins).
func unreachable(ctx context.Context, admins []adminRow, warnings int) {
	bounced := 0
	for _, a := range admins {
		if a.Bounced {
			bounced++
		}
	}
	switch {
	case len(admins) == 0:
		slog.ErrorContext(ctx, "There are warnings but no admin to email them to (users:make-admin).", "warnings", warnings)
	case bounced == len(admins):
		slog.ErrorContext(ctx, "There are warnings but every admin's address hard-bounced; the emails may not arrive "+
			"(bounces:forget once an address works).", "warnings", warnings, "admins", len(admins))
	}
}

// send emails one admin, so admins don't see each other's addresses.
func send(ctx context.Context, a adminRow, alert Alert) error {
	if err := mail.To(mail.Addr(a.Email)).Send(ctx, alert); err != nil {
		return fmt.Errorf("monitoring: emailing @%s: %w", a.Handle, err)
	}
	slog.InfoContext(ctx, "An admin was emailed about a warning.", "subject", alert.Subject, "admin", a.Handle)

	return nil
}

func started(ctx context.Context, w admin.Warning) Alert {
	return Alert{notices.Email{
		Language: "en",
		Subject:  "Warning: " + subject(w.Text),
		Heading:  "Something needs an admin",
		Lines:    []string{w.Text, "You get this email once an hour at most for this warning, and another when it clears."},
		Button:   "Open the admin overview",
		URL:      overviewURL(ctx),
	}}
}

func cleared(ctx context.Context, w admin.Warning) Alert {
	return Alert{notices.Email{
		Language: "en",
		Subject:  "Cleared: " + subject(w.Text),
		Heading:  "A warning cleared",
		Lines:    []string{"This warning no longer holds:", w.Text},
		Button:   "Open the admin overview",
		URL:      overviewURL(ctx),
	}}
}

// overviewURL is /admin on APP_URL.
func overviewURL(ctx context.Context) string {
	return strings.TrimSuffix(config.From(ctx).App.URL, "/") + "/admin"
}

// subject is the warning's first sentence, short enough for a subject.
func subject(text string) string {
	first, _, _ := strings.Cut(text, ". ")
	first = strings.TrimSuffix(first, ".")
	if r := []rune(first); len(r) > 90 {
		first = string(r[:89]) + "…"
	}

	return first
}
