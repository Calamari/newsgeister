// Package privacy runs a person's rights over their data: the data export
// ("Download my data", GDPR Art. 15 and 20), deleting the account (Art.
// 17) and the daily purge of what is kept only for a while (domain's
// Retain* periods, quoted by the privacy policy).
package privacy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/urls"

	"app/internal/domain"
	core "app/internal/privacy"
	"app/internal/store"
	"app/models"
	"app/notices"
	"app/services"
)

// Queue is where the export and the deletion run: someone waits for both.
const Queue = "privacy"

// Jobs are the queued jobs of this package.
var Jobs = []any{BuildExport{}, DeleteAccount{}}

// ErrTooSoon is returned for an export asked for within domain.ExportEvery
// of the last one.
var ErrTooSoon = errors.New("privacy: an export was made in the last 24 hours")

// RequestExport queues an export for the person, unless they had one
// that didn't fail within domain.ExportEvery; next is when they may ask
// again then. lang is the language of the email.
func RequestExport(ctx context.Context, user *models.User, lang string) (next time.Time, err error) {
	st := services.From(ctx).Store
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.Lock(ctx, "data-export", user.ID); err != nil {
			return err
		}
		last, ok, err := st.LatestExport(ctx, user.ID)
		if err != nil {
			return err
		}
		if ok && date.Now(ctx).Before(last.CreatedAt.Add(domain.ExportEvery)) {
			next = last.CreatedAt.Add(domain.ExportEvery)
			return ErrTooSoon
		}
		id, err := st.CreateExport(ctx, user.ID)
		if err != nil {
			return err
		}
		_, err = queue.Dispatch(ctx, BuildExport{ExportID: id, Language: lang})

		return err
	})

	return next, err
}

// NextExport is when the person may ask for an export, zero for now.
func NextExport(ctx context.Context, last store.Export, ok bool) time.Time {
	if !ok || !date.Now(ctx).Before(last.CreatedAt.Add(domain.ExportEvery)) {
		return time.Time{}
	}

	return last.CreatedAt.Add(domain.ExportEvery)
}

// BuildExport writes an export's ZIP to the exports disk and emails the
// person a link to it, signed and valid for domain.RetainExports.
type BuildExport struct {
	ExportID int64  `json:"export_id"`
	Language string `json:"language"`
}

func (BuildExport) JobName() string { return "privacy.export" }

func (BuildExport) JobOptions() queue.Options {
	return queue.Options{Queue: Queue, Tries: 3, Backoff: []time.Duration{30 * time.Second, 5 * time.Minute},
		Timeout: 5 * time.Minute}
}

func (j BuildExport) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	export, ok, err := svc.Store.Export(ctx, j.ExportID)
	if err != nil || !ok || export.Status != store.ExportPending {
		return err
	}
	var user models.User
	if err := db.From(ctx).QueryRowContext(ctx, `select id, handle, email from users where id = $1`, export.UserID).
		Scan(&user.ID, &user.Handle, &user.Email); db.IsNotFound(err) {
		return nil
	} else if err != nil {
		return err
	}

	path, size, err := Write(ctx, export.ID, &user)
	if err != nil {
		if a := queue.AttemptOf(ctx); a == nil || a.Number() >= j.JobOptions().Tries {
			slog.ErrorContext(ctx, "Building a data export failed for good.", "export", export.ID, "error", err)
			return svc.Store.ExportFailed(ctx, export.ID, err.Error())
		}
		return err
	}
	// Recorded under the lock the deletion takes too: either the deletion
	// finds this file in the export's row, or the export finds the person
	// gone and deletes it.
	expires := date.Now(ctx).Add(domain.RetainExports)
	var ready bool
	if err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := svc.Store.LockPerson(ctx, user.ID); err != nil {
			return err
		}
		var err error
		ready, err = svc.Store.ExportReady(ctx, export.ID, path, size, expires)
		return err
	}); err != nil {
		_ = storage.Use(svc.Exports.Disk).Delete(context.WithoutCancel(ctx), path)
		return err
	}
	if !ready {
		slog.InfoContext(ctx, "A data export was finished after its account was deleted; its file is deleted.", "export", export.ID)
		return storage.Use(svc.Exports.Disk).Delete(ctx, path)
	}
	link, err := urls.TemporarySignedRouteUntil(ctx, "exports.show", expires, "export", export.ID)
	if err != nil {
		return err
	}

	return mail.To(user.MailAddress()).Send(ctx, exportEmail(j.Language, link, expires))
}

// Write streams person's export into a new file on the exports disk and
// returns its path and size.
func Write(ctx context.Context, exportID int64, user *models.User) (string, int64, error) {
	svc := services.From(ctx)
	path := fmt.Sprintf("%s/%d-%s.zip", ExportFolder(user.ID), exportID, rand.Text())
	reader, writer := io.Pipe()
	counted := &counter{w: writer}
	go func() {
		err := core.Write(ctx, counted, svc.Store, user.ID, core.Meta{
			AppName: config.From(ctx).App.Name, Handle: user.Handle, At: date.Now(ctx), Retention: domain.RetainExports,
		})
		writer.CloseWithError(err)
	}()
	disk := storage.Use(svc.Exports.Disk)
	if err := disk.WriteStream(ctx, path, reader); err != nil {
		reader.CloseWithError(err)
		_ = disk.Delete(context.WithoutCancel(ctx), path)
		return "", 0, err
	}

	return path, counted.n, nil
}

// exportsRoot is the folder of every export, one folder per person in it.
const exportsRoot = "exports"

// ExportFolder is where the person's export files are.
func ExportFolder(userID int64) string { return fmt.Sprintf("%s/%d", exportsRoot, userID) }

type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)

	return n, err
}

func exportEmail(lang, link string, expires time.Time) notices.Email {
	days := int(domain.RetainExports / domain.Day)
	p := func(en, de string) string { return notices.Pick(lang, en, de) }

	return notices.Email{
		Language: lang,
		Subject:  p("Your data is ready to download", "Deine Daten stehen zum Download bereit"),
		Heading:  p("Your data is ready", "Deine Daten sind bereit"),
		Lines: []string{p(
			"You asked for a copy of your data. It is a ZIP of JSON files; its README says what each file holds.",
			"Du hast eine Kopie deiner Daten angefordert. Sie ist ein ZIP mit JSON-Dateien; die README darin erklärt jede Datei.")},
		Button: p("Download my data", "Meine Daten herunterladen"),
		URL:    link,
		After: []string{fmt.Sprintf(p(
			"The link works for %d days, until %s, and only while you are signed in. Then the file is deleted.",
			"Der Link gilt %d Tage, bis %s, und nur, wenn du angemeldet bist. Danach wird die Datei gelöscht."),
			days, expires.UTC().Format("2006-01-02 15:04 UTC")),
			p("Didn't ask for this? Change your password, and tell us.", "Du hast das nicht angefordert? Ändere dein Passwort und sag uns Bescheid.")},
	}
}
