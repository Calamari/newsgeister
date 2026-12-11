package privacy

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/auth"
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

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := services.From(ctx).Store.RequestDeletion(ctx, user.ID); err != nil {
			return err
		}
		_, err := queue.Dispatch(ctx, DeleteAccount{UserID: user.ID, Address: sealed, Language: lang})

		return err
	})
}

// DeleteAccount deletes a person's account, in this order:
//
//  1. billing.CloseAccount: the billing rows lose the person (a no-op
//     when there are none, nothing at Mollie while billing is off);
//  2. every session goes (RequestDeletion ended them already; a session
//     made since can't exist, but it costs nothing);
//  3. store.DeleteAccount deletes or anonymises the rest in one
//     transaction, and the export files are deleted;
//  4. the confirmation goes to the old address.
//
// A retry after step 3 finds the person gone and only sends the email.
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
		paths, err := svc.Store.ExportPaths(ctx, j.UserID)
		if err != nil {
			return err
		}
		now := date.Now(ctx)
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			_, err := svc.Store.DeleteAccount(ctx, j.UserID, store.Deletion{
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
				slog.WarnContext(ctx, "Deleting a deleted account's export file failed; the daily purge has no row for it.",
					"path", p, "error", err)
			}
		}
		slog.InfoContext(ctx, "An account was deleted.", "user", j.UserID)
	}

	address, err := crypt.DecryptString(ctx, j.Address)
	if err != nil {
		slog.WarnContext(ctx, "A deleted account's address could not be decrypted; no confirmation sent.", "user", j.UserID)
		return nil
	}

	return mail.To(mail.Addr(address)).Send(ctx, deletedEmail(j.Language))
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
