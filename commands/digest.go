package commands

import (
	"context"
	"flag"
	"fmt"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"

	"app/digest"
	core "app/internal/digest"
	"app/internal/domain"
	"app/models"
	"app/services"
)

// PreviewDigest sends a person's next morning digest now, without
// recording anything (`make digest-preview handle=ana`): to Mailpit when
// the app sends through it (MAIL_MAILER=smtp to this machine), otherwise
// to the log, never to a real inbox.
type PreviewDigest struct {
	language string
}

func (*PreviewDigest) Name() string { return "digest:preview" }
func (*PreviewDigest) Description() string {
	return "Send a person's morning digest now to Mailpit or the log, recording nothing; local and testing only"
}

func (p *PreviewDigest) Flags(flags *flag.FlagSet) {
	flags.StringVar(&p.language, "language", "", "Another summary `language` for the email (en, de)")
}

func (*PreviewDigest) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The handle of the account, with or without @", Required: true}}
}

func (p *PreviewDigest) Run(ctx context.Context, c *console.Console) error {
	if err := developmentOnly(ctx, "digest:preview"); err != nil {
		return err
	}
	user, err := userByHandle(ctx, c.Args[0])
	if err != nil {
		return err
	}
	email, ok, err := digest.Preview(ctx, user, p.language, date.Now(ctx))
	if err != nil {
		return err
	}
	if !ok {
		c.Infof("Nothing new for @%s since their last digest: no email would go out now.", user.Handle)
		return nil
	}
	mailer := services.From(ctx).PreviewMailer
	if err := mail.Use(mailer).To(user.MailAddress()).Send(ctx, email); err != nil {
		return err
	}
	c.Successf("Sent @%s's digest (%d stories) to the %s mailer.", user.Handle, len(email.Stories), mailer)

	return nil
}

// RunDigests runs the digest scheduler once, at --at instead of now when
// given, and sends what it queued at once in this process: a fake clock
// for trying the schedule (a DST morning) by hand. Only in the local and
// testing environments.
type RunDigests struct {
	at string
}

func (*RunDigests) Name() string { return "digest:run" }
func (*RunDigests) Description() string {
	return "Queue the due morning digests (at --at) and send them now; local and testing only"
}

func (r *RunDigests) Flags(flags *flag.FlagSet) {
	flags.StringVar(&r.at, "at", "", "The `time` to run at, RFC 3339 (2026-03-29T05:00:00Z); now when left out")
}

func (r *RunDigests) Run(ctx context.Context, c *console.Console) error {
	if err := developmentOnly(ctx, "digest:run"); err != nil {
		return err
	}
	now := date.Now(ctx)
	if r.at != "" {
		at, err := time.Parse(time.RFC3339, r.at)
		if err != nil {
			return fmt.Errorf("--at: %w", err)
		}
		now = at
	}
	queued, err := digest.QueueDueAt(ctx, now)
	if err != nil {
		return err
	}
	c.Infof("At %s: %d digests due.", now.UTC().Format(time.RFC3339), len(queued))
	st := services.From(ctx).Store
	for _, job := range queued {
		day, err := core.ParseDay(job.Day)
		if err != nil {
			return err
		}
		if err := digest.SendAt(ctx, job.UserID, day, now); err != nil {
			c.Errorf("user %d, %s: %v", job.UserID, job.Day, err)
			continue
		}
		row, _, err := st.DigestSendOf(ctx, job.UserID, day, false)
		if err != nil {
			return err
		}
		c.Infof("user %d, %s (due %s): %s %s", job.UserID, job.Day, row.DueAt.Format(time.RFC3339), row.Status, row.Reason)
	}

	return nil
}

// developmentOnly refuses a command outside the local and testing
// environments: staging and production send real email to real people.
func developmentOnly(ctx context.Context, name string) error {
	switch env := config.From(ctx).App.Env; env {
	case config.Local, config.Testing:
		return nil
	default:
		return fmt.Errorf("%s only runs with APP_ENV=local or testing, not %s: there the scheduler sends the digests", name, env)
	}
}

func userByHandle(ctx context.Context, handle string) (*models.User, error) {
	handle = domain.NormalizeHandle(handle)
	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `select id from users where handle = $1`, handle).Scan(&id)
	if db.IsNotFound(err) {
		return nil, fmt.Errorf("no account has the handle @%s", handle)
	}
	if err != nil {
		return nil, err
	}
	user, err := model.Find[models.User](ctx, id)

	return &user, err
}
