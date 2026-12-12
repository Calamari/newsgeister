// Package mailers holds the ways NewsGeister hands email to a provider.
// MAIL_MAILER names one of them. Laravel Go brings log, resend, ses and
// failover; this package adds smtp (any provider's SMTP submission, and
// Mailpit locally) and eusend (its HTTP API), one file each.
//
// To add a provider, write its transport in a file of its own, with a
// constructor that reads its MAIL_<DRIVER>_* settings, and list it in
// drivers below (docs/how-to/mail.md).
package mailers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/mail"
	"go.laravel.com/mail/resend"
	"go.laravel.com/mail/ses"

	"app/metrics"
)

// SendTimeout bounds one delivery through smtp or eusend, from
// connecting to the provider's answer. The jobs that send email run for
// at most a minute (the framework's mail job, the invite) or two (the
// digest), so the failover mailer can try a second mailer after the first
// one timed out, and still finish in time: two of ours take at most 50 s,
// one of ours and resend or ses (30 s each) 55 s (docs/how-to/mail.md).
const SendTimeout = 25 * time.Second

// Driver is one way to send email, under the name MAIL_MAILER selects.
type Driver struct {
	Name string
	// New builds the transport from the driver's own settings, refusing
	// settings that can't work (or, in production, that must not). Nil for
	// Laravel Go's own mailers, which the framework builds.
	New func(env *config.Env, cfg *config.Config) (mail.Transport, error)
}

// drivers is every mailer MAIL_MAILER may name.
var drivers = []Driver{
	{Name: "log"},
	{Name: "resend"},
	{Name: "ses"},
	{Name: "failover"},
	{Name: "smtp", New: newSMTP},
	{Name: "eusend", New: newEusend},
}

// Names lists the mailers MAIL_MAILER may name.
func Names() []string {
	names := make([]string, len(drivers))
	for i, d := range drivers {
		names[i] = d.Name
	}

	return names
}

// Configure reads MAIL_FAILOVER, the mailers the failover mailer tries in
// order (default: resend, then ses).
func Configure(cfg *config.Config, env *config.Env) {
	if list := env.List("MAIL_FAILOVER"); len(list) > 0 {
		cfg.Mail.Failover = list
	}
}

// Register builds our own drivers and registers them with the app. The
// settings of a driver that is in use (MAIL_MAILER, or a mailer the
// failover mailer tries) must be right, or the app doesn't start. Any
// other driver with wrong or missing settings is still registered, so a
// mail.Use of it fails with the reason when it sends, while a log setup
// (as in CI) needs no SMTP settings at all.
//
// Every mailer, the framework's log, resend and ses included, first asks
// hooks.Hold whether an email must not go out (mail to a deleted account,
// to an address that bounced); such an email is dropped as if sent. Each
// email the provider takes is passed to hooks.Sent.
func Register(app *laravel.Registrar, hooks Hooks) error {
	cfg := app.Config()
	used := inUse(cfg.Mail)
	held := func(next mail.Transport) Held { return Held{Next: next, Hooks: hooks} }
	app.Mailer("log", held(mail.LogTransport{Logger: slog.Default()}))
	app.Mailer("resend", held(&resend.Transport{Key: cfg.Mail.Resend.Key}))
	app.Mailer("ses", held(ses.New(cfg.Mail.SES)))

	var errs []error
	for _, d := range drivers {
		if d.New == nil {
			continue
		}
		transport, err := d.New(app.Env(), cfg)
		if err == nil && used[d.Name] && cfg.App.Env == config.Production {
			if c, ok := transport.(interface{ CheckResolved(context.Context) error }); ok {
				err = c.CheckResolved(context.Background())
			}
		}
		if err != nil {
			if used[d.Name] {
				errs = append(errs, err)
			}
			// Registered all the same, so the app's own check of
			// MAIL_MAILER doesn't add that the mailer doesn't exist.
			transport = unavailable{err}
		}
		app.Mailer(d.Name, held(transport))
	}

	return errors.Join(errs...)
}

// PreviewMailer is the mailer a development preview goes through: the
// default one when it keeps the email on this machine (SMTP to Mailpit:
// a loopback MAIL_HOST and Mailpit's port, FORWARD_MAILPIT_PORT or its
// own 1025), the log otherwise.
func PreviewMailer(env *config.Env, mailer string) string {
	if mailer != "smtp" || !isLoopback(env.String("MAIL_HOST", "")) {
		return "log"
	}
	port, err := strconv.Atoi(strings.TrimSpace(env.String("MAIL_PORT", "")))
	mailpit := []int{1025, env.Int("FORWARD_MAILPIT_PORT", 1125)}
	if err != nil || !slices.Contains(mailpit, port) {
		return "log"
	}

	return mailer
}

// inUse names the mailers that sending uses: the default one, and the
// ones the failover mailer tries when it is the default.
func inUse(m config.Mail) map[string]bool {
	used := map[string]bool{m.Mailer: true}
	if m.Mailer == "failover" {
		order := m.Failover
		if len(order) == 0 {
			order = []string{"resend", "ses"}
		}
		for _, name := range order {
			used[name] = true
		}
	}

	return used
}

// Hooks are what every mailer asks and tells about each email.
type Hooks struct {
	// Hold says why the email must not go out, empty when it may.
	Hold func(context.Context, *mail.Email) string
	// Sent is told of each email the provider took.
	Sent func(context.Context, *mail.Email)
	// Kind names the email's kind for the metrics (digest, invite,
	// account).
	Kind func(*mail.Email) string
}

// Held is a mailer that drops the emails Hold says must not go out, and
// sends the rest through Next.
type Held struct {
	Next mail.Transport
	Hooks
}

func (h Held) Send(ctx context.Context, email *mail.Email) error {
	kind := "account"
	if h.Kind != nil {
		kind = h.Kind(email)
	}
	if h.Hold != nil {
		if reason := h.Hold(ctx, email); reason != "" {
			slog.InfoContext(ctx, "An email was dropped.", "id", email.ID, "mailable", email.MailableName, "reason", reason)
			metrics.MailSent.WithLabelValues(kind, "held").Inc()
			return nil
		}
	}
	if err := h.Next.Send(ctx, email); err != nil {
		metrics.MailSent.WithLabelValues(kind, "failed").Inc()
		return err
	}
	metrics.MailSent.WithLabelValues(kind, "sent").Inc()
	if h.Sent != nil {
		h.Sent(ctx, email)
	}

	return nil
}

// Unwrap is the mailer Held sends through.
func (h Held) Unwrap() mail.Transport { return h.Next }

// unavailable is a driver whose settings were refused; it isn't in use,
// so the app starts, but sending through it says why it can't.
type unavailable struct{ err error }

func (u unavailable) Send(context.Context, *mail.Email) error {
	return permanent{fmt.Errorf("mail: this mailer isn't set up: %w", u.err)}
}

// permanent marks an error that another try can't change, so the queue
// fails the email at once instead of retrying.
type permanent struct{ error }

func (permanent) Permanent() bool { return true }

func (p permanent) Unwrap() error { return p.error }
