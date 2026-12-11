// Package limits holds the limits on what makes NewsGeister send an email
// that the request doesn't send to its own sender, and the keys they count
// under. docs/how-to/limits.md lists every route, command and job that
// sends mail or calls a model, with its limits.
//
// A limit per recipient counts under a keyed hash of the address
// (EMAIL_HMAC_KEY), never the address itself. A request over it is
// answered exactly as one under it: the mail just isn't sent, so the
// answer can't tell whether an address has an account.
package limits

import (
	"context"
	"encoding/hex"
	"errors"
	"log/slog"

	"go.laravel.com/rate"

	"app/internal/domain"
	"app/services"
)

// Mail kinds with a limit per recipient address.
const (
	// PasswordLinks: password reset links, whoever asks for them.
	PasswordLinks = "password-links"
	// EmailChangeLinks: links that confirm a new address for an account.
	EmailChangeLinks = "email-change-links"
	// AddressInUse: the note to an account's owner that someone tried to
	// use their address.
	AddressInUse = "address-in-use"
	// ReportReceipts: confirmations of a report (Art. 16 (4) DSA) to the
	// address the reporter gave.
	ReportReceipts = "report-receipts"
)

// ReportReceiptsPerDay is how many report confirmations one address gets
// a day, whoever sends the reports: the form can name anyone's address.
const ReportReceiptsPerDay = 3

// PerRecipient are the limits of each kind, per address.
var PerRecipient = map[string][]rate.Limit{
	PasswordLinks:    {rate.PerHour(3), rate.PerDay(5)},
	EmailChangeLinks: {rate.PerHour(3), rate.PerDay(5)},
	AddressInUse:     {rate.PerHour(1), rate.PerDay(3)},
	ReportReceipts:   {rate.PerDay(ReportReceiptsPerDay)},
}

// Limits per client of the routes that send mail, on top of their
// per-minute throttles (routes/web.go).
var (
	// RegistrationsPerIPDay: sign-ups (and so verification emails and
	// address-in-use notes) from one address a day.
	RegistrationsPerIPDay = rate.PerDay(20)
	// PasswordLinksPerIPDay: reset requests from one IP address a day.
	PasswordLinksPerIPDay = rate.PerDay(30)
	// VerificationLinksPerDay: resent verification emails per person a day.
	VerificationLinksPerDay = rate.PerDay(10)
	// EmailChangesPerDay: email change requests per person a day.
	EmailChangesPerDay = rate.PerDay(10)
)

// Recipient takes one mail of kind to address and reports whether it fits
// the address's limits. A failure to count lets the mail go (and is
// logged): the limit is a guard against floods, not a gate for mail.
func Recipient(ctx context.Context, kind, address string) bool {
	limits := PerRecipient[kind]
	if len(limits) == 0 {
		return true
	}
	mac := domain.EmailHMAC(services.From(ctx).Social.EmailKey, address)
	_, err := rate.Attempt(ctx, "mail-to:"+kind+":"+hex.EncodeToString(mac), limits[0], limits[1:]...)
	if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		slog.InfoContext(ctx, "A mail wasn't sent: its address had enough of this kind.", "kind", kind, "retry_after", tooMany.RetryAfter)
		return false
	}
	if err != nil {
		slog.ErrorContext(ctx, "Counting a mail per address failed; it goes out.", "kind", kind, "error", err)
	}

	return true
}
