// Package bounces acts on the hard bounces and spam complaints the mail
// providers report through their webhooks (handlers/mailwebhooks,
// internal/mailhooks), and keeps mail from going where it must not.
//
// Only the keyed hash of an address is stored (email_bounces), never the
// address. What each report stops:
//
//   - a complaint (the person marked our email as spam): the morning
//     digest (digest.SuppressFor, Settings says why) and invites (the
//     opt-out list). Every other email we send is one the person asked
//     for at that moment (a password or verification link, an email
//     change, a data export) or a security or legal notice (someone used
//     their address, an account deletion, a moderation decision, a
//     receipt), and keeps going;
//   - a hard bounce: all of the above, and every other email to the
//     address, password resets included, since it can't arrive. Settings
//     tells the person their address bounces.
package bounces

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/queue"

	"app/digest"
	"app/internal/domain"
	"app/internal/mailhooks"
	"app/internal/store"
	"app/metrics"
	"app/services"
	"app/social"
)

// Queue is the mail queue: a report is acted on before the next email.
const Queue = "mail"

// Jobs are the package's queued jobs.
var Jobs = []any{Record{}}

// Receive takes a checked webhook delivery: a retry or replay of one
// already taken does nothing, and the reports are queued as one job
// carrying the addresses' keyed hashes only.
func Receive(ctx context.Context, provider string, d mailhooks.Delivery) (fresh bool, err error) {
	svc := services.From(ctx)
	// The delivery's id and its jobs commit together: a failure leaves
	// neither, and the provider's retry is taken as new.
	err = db.Transaction(ctx, func(ctx context.Context) error {
		fresh, err = svc.Store.RecordMailDelivery(ctx, provider, d.ID)
		if err != nil || !fresh {
			return err
		}
		for _, e := range d.Events {
			job := Record{Provider: provider, Kind: string(e.Kind)}
			for _, address := range e.Recipients {
				if address = domain.NormalizeEmail(address); address != "" {
					job.Addresses = append(job.Addresses, domain.EmailHMAC(svc.Social.EmailKey, address))
				}
			}
			if len(job.Addresses) == 0 {
				continue
			}
			if _, err := queue.Dispatch(ctx, job); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && fresh {
		for _, e := range d.Events {
			metrics.MailEvents.WithLabelValues(provider, string(e.Kind)).Inc()
		}
	}

	return fresh, err
}

// Record acts on one report for its addresses (keyed hashes).
type Record struct {
	Provider  string   `json:"provider"`
	Kind      string   `json:"kind"`
	Addresses [][]byte `json:"addresses"`
}

func (Record) JobName() string { return "bounces.record" }

func (Record) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 5, Backoff: []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute}}
}

func (j Record) Handle(ctx context.Context) error {
	st := services.From(ctx).Store
	reason := "complaint"
	if j.Kind == string(mailhooks.Bounce) {
		reason = "bounce"
	}
	for _, hmac := range j.Addresses {
		if err := st.RecordBounce(ctx, hmac, reason, j.Provider); err != nil {
			return err
		}
		// Invites: the opt-out list, as the invite's own link does.
		if err := st.Suppress(ctx, hmac); err != nil {
			return err
		}
		ids, err := st.UsersByEmailHMAC(ctx, hmac)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := digest.SuppressFor(ctx, id, reason); err != nil {
				return err
			}
		}
		slog.InfoContext(ctx, "A provider reported an address; mail to it is held back.", "provider", j.Provider,
			"kind", reason, "accounts", len(ids))
	}
	return st.CountMail(ctx, counts(reason, len(j.Addresses)))
}

// Hold says why an email must not go out to one of its recipients, empty
// when it may: any email to an address that hard-bounced, and the digest
// and invites to one that complained.
func Hold(ctx context.Context, email *mail.Email) string {
	st := services.From(ctx).Store
	key := services.From(ctx).Social.EmailKey
	for _, list := range [][]mail.Address{email.To, email.CC, email.BCC} {
		for _, a := range list {
			kind, err := st.BounceKind(ctx, domain.EmailHMAC(key, a.Email))
			if err != nil {
				slog.ErrorContext(ctx, "Checking a recipient against bounces failed; the mail goes out.", "error", err)
				continue
			}
			switch {
			case kind == "bounce":
				return "the address hard-bounced"
			case kind == "complaint" && slices.Contains(optional, email.MailableName):
				return "the address complained about our email"
			}
		}
	}

	return ""
}

// optional are the emails nobody asked for at that moment: they stop for
// an address that complained.
var optional = []string{fmt.Sprintf("%T", digest.Email{}), fmt.Sprintf("%T", social.InviteEmail{})}

// Kind is the email's kind for the metrics: digest, invite or account.
func Kind(email *mail.Email) string {
	switch email.MailableName {
	case optional[0]:
		return "digest"
	case optional[1]:
		return "invite"
	}

	return "account"
}

// Sent counts an email the provider took, for the overview's rates.
func Sent(ctx context.Context, email *mail.Email) {
	if err := services.From(ctx).Store.CountMail(ctx, counts("sent", 1)); err != nil {
		slog.WarnContext(ctx, "Counting a sent email failed.", "error", err)
	}
}

// Bounces reports whether the address hard-bounced.
func Bounces(ctx context.Context, address string) (bool, error) {
	svc := services.From(ctx)
	kind, err := svc.Store.BounceKind(ctx, domain.EmailHMAC(svc.Social.EmailKey, address))

	return kind == "bounce", err
}

// Forget forgets the address's hard bounce: the person says it works
// again. The next bounce puts it back.
func Forget(ctx context.Context, address string) (bool, error) {
	svc := services.From(ctx)

	return svc.Store.ClearBounce(ctx, domain.EmailHMAC(svc.Social.EmailKey, address))
}

func counts(kind string, n int) store.MailCounts {
	switch kind {
	case "bounce":
		return store.MailCounts{Bounced: int64(n)}
	case "complaint":
		return store.MailCounts{Complained: int64(n)}
	}

	return store.MailCounts{Sent: int64(n)}
}
