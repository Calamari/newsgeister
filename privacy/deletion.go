package privacy

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/billing"
	"app/internal/domain"
	"app/internal/store"
	"app/models"
	"app/notices"
	"app/services"
)

// RequestDeletion starts deleting the person's account: they are signed
// out everywhere at once and can't sign in again, and the job that
// deletes everything runs right away. Their address travels in the job
// encrypted with the application key, for the confirmation email.
func RequestDeletion(ctx context.Context, user *models.User, lang string) error {
	sealed, err := crypt.EncryptString(ctx, user.Email)
	if err != nil {
		return err
	}

	if err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := services.From(ctx).Store.RequestDeletion(ctx, user.ID); err != nil {
			return err
		}
		_, err := queue.Dispatch(ctx, DeleteAccount{UserID: user.ID, Address: sealed, Language: lang})

		return err
	}); err != nil {
		return err
	}
	markGone(ctx, user.Email)

	return nil
}

// SweepDeletions queues the deletion of every account whose deletion was
// asked for more than domain.RetryDeletionsAfter ago and that still
// exists: its job failed for good (all its tries), or was lost. The
// scheduler runs it every hour; /admin warns about deletions waiting for
// more than a day.
func SweepDeletions(ctx context.Context) error {
	svc := services.From(ctx)
	waiting, err := svc.Store.WaitingDeletions(ctx, date.Now(ctx).Add(-domain.RetryDeletionsAfter), 100)
	if err != nil {
		return err
	}
	var errs []error
	for _, w := range waiting {
		sealed, err := crypt.EncryptString(ctx, w.Email)
		if err == nil {
			_, err = queue.Dispatch(ctx, DeleteAccount{UserID: w.UserID, Address: sealed, Language: w.Language})
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		markGone(ctx, w.Email)
		slog.WarnContext(ctx, "An account deletion was still waiting; it is queued again.", "user", w.UserID)
	}

	return errors.Join(errs...)
}

// DeleteAccount deletes a person's account, in this order:
//
//  1. billing.CloseAccount: the billing rows lose the person (a no-op
//     when there are none; while billing is off, a subscription that
//     still looks live is ended in the database only, for an admin to
//     check at Mollie);
//  2. every session goes (RequestDeletion ended them already; a session
//     made since can't exist, but it costs nothing);
//  3. store.DeleteAccount deletes or anonymises the rest in one
//     transaction, and the export files are deleted;
//  4. the confirmation goes to the old address, once.
//
// A retry after step 3 finds the person gone and only sends the email.
// A job that failed all its tries is queued again by SweepDeletions.
type DeleteAccount struct {
	UserID   int64  `json:"user_id"`
	Address  string `json:"address"`
	Language string `json:"language"`
}

func (DeleteAccount) JobName() string { return "privacy.delete-account" }

func (DeleteAccount) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 5, Backoff: []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute},
		Timeout: 2 * time.Minute}
}

func (j DeleteAccount) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	exists, err := db.Table("users").WhereEq("id", j.UserID).Exists(ctx)
	if err != nil {
		return err
	}
	if exists {
		if err := billing.CloseAccount(ctx, j.UserID); err != nil {
			slog.ErrorContext(ctx, "Closing billing for an account deletion failed.", "user", j.UserID, "error", err)
			return err
		}
		now := date.Now(ctx)
		var paths []string
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			// The export job records its file under the same lock.
			if err := svc.Store.LockPerson(ctx, j.UserID); err != nil {
				return err
			}
			var err error
			if paths, err = svc.Store.ExportPaths(ctx, j.UserID); err != nil {
				return err
			}
			_, err = svc.Store.DeleteAccount(ctx, j.UserID, store.Deletion{
				HandleUntil:   now.Add(domain.RetainDeletedHandles),
				ReceiptsUntil: domain.ReceiptRetainedUntil,
			})
			return err
		}); err != nil {
			return err
		}
		disk := storage.Use(svc.Exports.Disk)
		for _, p := range paths {
			if err := disk.Delete(ctx, p); err != nil {
				slog.WarnContext(ctx, "Deleting a deleted account's export file failed; the daily purge deletes it.",
					"path", p, "error", err)
			}
		}
		// And whatever else is in the person's folder: a file an export
		// job is still writing lands there too, and is deleted by the job
		// or by the daily purge.
		if err := disk.DeleteDirectory(ctx, ExportFolder(j.UserID)); err != nil {
			slog.WarnContext(ctx, "Deleting a deleted account's export folder failed; the daily purge deletes it.",
				"user", j.UserID, "error", err)
		}
		slog.InfoContext(ctx, "An account was deleted.", "user", j.UserID)
	}

	address, err := crypt.DecryptString(ctx, j.Address)
	if err != nil {
		slog.WarnContext(ctx, "A deleted account's address could not be decrypted; no confirmation sent.", "user", j.UserID)
		return nil
	}
	// One confirmation, however many jobs ran (the hourly sweep may have
	// queued a second one while the first still waited).
	key := "privacy.farewell:" + strconv.FormatInt(j.UserID, 10)
	first, err := cache.Add(ctx, key, true, domain.RetainGoneAddresses)
	if err != nil {
		return err
	}
	if !first {
		return nil
	}
	if err := mail.To(mail.Addr(address)).Send(ctx, Farewell{deletedEmail(j.Language)}); err != nil {
		// Sent on the next try.
		if ferr := cache.Forget(ctx, key); ferr != nil {
			err = errors.Join(err, ferr)
		}
		return err
	}

	return nil
}

// Farewell is the confirmation of a deletion: the one mail that still
// goes to the address of a deleted account (Undeliverable lets it pass).
type Farewell struct{ notices.Email }

// farewellName is Farewell's mailable name, as the mail package records it.
var farewellName = fmt.Sprintf("%T", Farewell{})

// markGone records that the address belongs to an account being deleted,
// for domain.RetainGoneAddresses, as a keyed hash: Undeliverable keeps the
// mail queued for it from going out.
func markGone(ctx context.Context, address string) {
	if err := cache.Put(ctx, goneKey(ctx, address), true, domain.RetainGoneAddresses); err != nil {
		slog.ErrorContext(ctx, "Recording a deleted account's address failed; mail queued for it may still go out.", "error", err)
	}
}

func goneKey(ctx context.Context, address string) string {
	return "privacy.gone:" + hex.EncodeToString(domain.EmailHMAC(services.From(ctx).Social.EmailKey, domain.NormalizeEmail(address)))
}

// Undeliverable reports whether an email must not go out: it is to an
// account whose deletion was asked for (or done) in the last
// domain.RetainGoneAddresses, and isn't the deletion's confirmation. Mail
// queued before the deletion would otherwise reach the person after it.
// Every mailer checks it before sending (mailers.Register).
func Undeliverable(ctx context.Context, email *mail.Email) bool {
	if email.MailableName == farewellName {
		return false
	}
	for _, list := range [][]mail.Address{email.To, email.CC, email.BCC} {
		for _, a := range list {
			if gone, err := cache.Has(ctx, goneKey(ctx, a.Email)); err != nil {
				slog.ErrorContext(ctx, "Checking a recipient against deleted accounts failed; the mail goes out.", "error", err)
			} else if gone {
				return true
			}
		}
	}

	return false
}

func itoa(n int) string { return strconv.Itoa(n) }

func deletedEmail(lang string) notices.Email {
	p := func(en, de string) string { return notices.Pick(lang, en, de) }
	days := int(domain.RetainDeletedHandles / domain.Day)

	return notices.Email{
		Language: lang,
		Subject:  p("Your NewsGeister account is deleted", "Dein NewsGeister-Konto ist gelöscht"),
		Heading:  p("Your account is deleted", "Dein Konto ist gelöscht"),
		Lines: []string{
			p("As you asked, we deleted your account and everything in it: your sources, rules, votes, saved stories, "+
				"history, friends, recommendations, comments, invites and agent conversations.",
				"Wie gewünscht haben wir dein Konto mit allem darin gelöscht: Quellen, Regeln, Bewertungen, gespeicherte "+
					"Artikel, Verlauf, Freunde, Empfehlungen, Kommentare, Einladungen und Gespräche mit dem Agenten."),
			p("What we keep, without your name or address: receipts for the time the tax law asks (they are linked to "+
				"no account), and reports about content, as the privacy policy says. "+
				"Your handle stays blocked for everyone for "+itoa(days)+" days.",
				"Was wir behalten, ohne deinen Namen und deine Adresse: Belege so lange, wie das Steuerrecht es verlangt "+
					"(mit keinem Konto verbunden), und Meldungen zu Inhalten, wie die Datenschutzerklärung es beschreibt. "+
					"Dein Handle bleibt "+itoa(days)+" Tage lang für alle gesperrt."),
			p("This is the last email we send to this address.", "Das ist die letzte E-Mail an diese Adresse."),
		},
	}
}

// Deleting signs out a person whose account is being deleted, should a
// session of theirs survive RequestDeletion.
type Deleting struct{}

func (Deleting) Handle(r *web.Request, next web.Next) *web.Response {
	if u := models.CurrentUser(r); u != nil && u.DeletionRequestedAt != nil {
		if err := auth.Logout(r); err != nil {
			return web.Fail(err)
		}
		r.Session().Invalidate()
		return web.Redirect("/").WithStatus(http.StatusSeeOther)
	}

	return next(r)
}
