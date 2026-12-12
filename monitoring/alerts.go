// Package monitoring watches the running app: monitor:check emails the
// admins the /admin warnings (Check), the metrics endpoint serves the
// Prometheus metrics (Serve, Requests, Database), and error tracking
// sends errors to a Sentry-compatible service when SENTRY_DSN is set
// (Tracking). docs/how-to/monitoring.md.
package monitoring

import (
	"context"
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
	Key             string     `db:"key"`
	Active          bool       `db:"active"`
	NotifiedAt      *time.Time `db:"notified_at"`
	EpisodeNotified bool       `db:"episode_notified"`
}

// Result is what one check found and sent.
type Result struct {
	// Active counts the warnings that hold now; Started and Cleared the
	// emails about them sent (to every admin).
	Active, Started, Cleared int
}

// Check compares the /admin warnings with those it saw last time and
// emails the admins when one starts (at most once an hour per warning:
// one that clears and comes back within the hour is mailed when the hour
// is up, if it is still there) and when one it mailed about clears. The
// email goes out directly, not through the mail queue, since a stuck
// queue is one of the things it reports.
func Check(ctx context.Context) (Result, error) {
	var res Result
	now := date.Now(ctx).UTC()
	state, err := admin.Load(ctx, now)
	if err != nil {
		return res, err
	}
	warnings := state.Warnings()
	res.Active = len(warnings)
	rows, err := db.Select[alertRow](ctx, `select key, active, notified_at, episode_notified from monitor_alerts`)
	if err != nil {
		return res, err
	}
	known := map[string]alertRow{}
	for _, r := range rows {
		known[r.Key] = r
	}
	admins, err := db.Select[string](ctx, `
		select email from users where is_admin and email_verified_at is not null and deletion_requested_at is null order by id`)
	if err != nil {
		return res, err
	}
	if len(admins) == 0 && len(warnings) > 0 {
		slog.WarnContext(ctx, "There are warnings but no admin to email them to (users:make-admin).", "warnings", len(warnings))
	}

	current := map[string]bool{}
	for _, w := range warnings {
		current[w.Key] = true
		row, seen := known[w.Key]
		mayMail := row.NotifiedAt == nil || now.Sub(row.NotifiedAt.UTC()) >= AlertEvery
		switch {
		case !seen || !row.Active:
			notified := false
			if mayMail && len(admins) > 0 {
				if err := send(ctx, admins, started(ctx, w)); err != nil {
					return res, err
				}
				notified = true
				res.Started++
			}
			if _, err := db.Exec(ctx, `
				insert into monitor_alerts (key, text, active, since, notified_at, episode_notified) values ($1, $2, true, $3, $4, $5)
				on conflict (key) do update set text = excluded.text, active = true, since = excluded.since,
					notified_at = coalesce(excluded.notified_at, monitor_alerts.notified_at), episode_notified = excluded.episode_notified`,
				w.Key, w.Text, now, when(notified, now), notified); err != nil {
				return res, err
			}
		case !row.EpisodeNotified && mayMail && len(admins) > 0:
			if err := send(ctx, admins, started(ctx, w)); err != nil {
				return res, err
			}
			res.Started++
			if _, err := db.Exec(ctx, `update monitor_alerts set text = $2, notified_at = $3, episode_notified = true where key = $1`,
				w.Key, w.Text, now); err != nil {
				return res, err
			}
		default:
			if _, err := db.Exec(ctx, `update monitor_alerts set text = $2 where key = $1`, w.Key, w.Text); err != nil {
				return res, err
			}
		}
	}
	for _, row := range rows {
		if !row.Active || current[row.Key] {
			continue
		}
		if row.EpisodeNotified && len(admins) > 0 {
			text, err := db.SelectOne[string](ctx, `select text from monitor_alerts where key = $1`, row.Key)
			if err != nil {
				return res, err
			}
			if err := send(ctx, admins, cleared(ctx, admin.Warning{Key: row.Key, Text: text})); err != nil {
				return res, err
			}
			res.Cleared++
		}
		if _, err := db.Exec(ctx, `update monitor_alerts set active = false, cleared_at = $2, episode_notified = false where key = $1`,
			row.Key, now); err != nil {
			return res, err
		}
	}

	return res, nil
}

func when(ok bool, t time.Time) *time.Time {
	if !ok {
		return nil
	}

	return &t
}

// send emails each admin on their own, so they don't see each other's
// addresses.
func send(ctx context.Context, admins []string, alert Alert) error {
	for _, address := range admins {
		if err := mail.To(mail.Addr(address)).Send(ctx, alert); err != nil {
			return fmt.Errorf("monitoring: emailing an admin: %w", err)
		}
	}
	slog.InfoContext(ctx, "Admins emailed about a warning.", "subject", alert.Subject, "admins", len(admins))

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
