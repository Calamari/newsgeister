package accounts

import (
	"context"
	"crypto/sha1"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/legal"
	"app/limits"
	"app/models"
	"app/notices"
)

// MailQueue carries account mail, which someone is waiting for, ahead of the
// ingest jobs on the default queue.
const MailQueue = "mail"

// SendVerificationLink is auth.SendVerificationLink on the mail queue.
func SendVerificationLink(r *web.Request, user *models.User) error {
	return auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error {
		return mail.To(user).OnQueue(MailQueue).Queue(ctx, VerificationEmail{URL: link, Language: legal.Lang(r)})
	})
}

// VerifyEmailSignedOut is auth.VerifyEmail for someone who opens the link
// signed out, in the browser they signed up in: that session and the signed
// link together prove both the password and the inbox, so the address is
// verified without signing in. Anywhere else it returns
// auth.ErrUnauthenticated, so that whoever opens the link signs in first:
// otherwise someone who signed up with another person's address would have
// it verified by that person's click.
//
// auth.VerifyEmail needs a signed-in user, so this repeats its check of the
// {id} and {hash} parameters and returns the same errors, and
// auth.ErrInvalidVerificationLink for an account being deleted.
func VerifyEmailSignedOut(r *web.Request) (*models.User, error) {
	if err := urls.Verify(r, r.URL); err != nil {
		return nil, err
	}
	signUp, ok := r.Session().Value[SignUp](SignUpKey)
	if !ok || signUp.UserID == 0 || strconv.FormatInt(signUp.UserID, 10) != r.PathValue("id") {
		return nil, auth.ErrUnauthenticated
	}

	user, err := model.Find[models.User](r, signUp.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrInvalidVerificationLink
	}
	if err != nil {
		return nil, err
	}
	if user.DeletionRequestedAt != nil ||
		subtle.ConstantTimeCompare([]byte(r.PathValue("hash")), []byte(verificationHash(user.EmailForVerification()))) != 1 {
		return nil, auth.ErrInvalidVerificationLink
	}

	if !user.HasVerifiedEmail() {
		if err := model.Update(r, &user, db.Values{"email_verified_at": date.Now(r)}); err != nil {
			return nil, err
		}
	}

	return &user, nil
}

// verificationHash is the {hash} of auth.VerificationLink.
func verificationHash(email string) string {
	sum := sha1.Sum([]byte(email))

	return hex.EncodeToString(sum[:])
}

// SendResetLink is auth.SendResetLink on the mail queue, within the
// address's limits (limits.PasswordLinks), counted whether or not the
// address has an account.
func SendResetLink(r *web.Request, email string) error {
	if !limits.Recipient(r, limits.PasswordLinks, email) {
		return nil
	}

	return auth.SendResetLinkWith(r, email, func(ctx context.Context, user *models.User, link string) error {
		return mail.To(user).OnQueue(MailQueue).Queue(ctx, ResetPasswordEmail{URL: link, Language: legal.Lang(r)})
	})
}

// VerificationEmail is the framework's verification email in the
// person's language; the link works for an hour (auth's lifetime). It is
// a type of its own so that it reaches a bounced address (bounces.always).
type VerificationEmail struct {
	URL      string
	Language string
}

func (m VerificationEmail) Build() mail.Message {
	lang, link := m.Language, m.URL
	p := func(en, de string) string { return notices.Pick(lang, en, de) }

	return notices.Email{
		Language: lang,
		Subject:  p("Verify your email address", "Bestätige deine E-Mail-Adresse"),
		Heading:  p("Verify your email address", "Bestätige deine E-Mail-Adresse"),
		Lines: []string{p("Use the button below to verify the email address for your NewsGeister account.",
			"Bestätige mit dem Button unten die E-Mail-Adresse deines NewsGeister-Kontos.")},
		Button: p("Verify email address", "E-Mail-Adresse bestätigen"),
		URL:    link,
		After: []string{p("This link expires in 60 minutes. If you didn't create an account, you can ignore this email.",
			"Dieser Link gilt 60 Minuten. Wenn du kein Konto angelegt hast, kannst du diese E-Mail ignorieren.")},
	}.Build()
}

// ResetPasswordEmail is the framework's password reset email in the
// person's language; the link works for an hour (auth's lifetime).
type ResetPasswordEmail struct {
	URL      string
	Language string
}

func (m ResetPasswordEmail) Build() mail.Message {
	lang, link := m.Language, m.URL
	p := func(en, de string) string { return notices.Pick(lang, en, de) }

	return notices.Email{
		Language: lang,
		Subject:  p("Reset your password", "Setz dein Passwort zurück"),
		Heading:  p("Reset your password", "Setz dein Passwort zurück"),
		Lines: []string{p("We received a request to reset the password for your NewsGeister account. Use the button below to choose a new password.",
			"Jemand möchte das Passwort deines NewsGeister-Kontos zurücksetzen. Wähl mit dem Button unten ein neues Passwort.")},
		Button: p("Reset password", "Passwort zurücksetzen"),
		URL:    link,
		After: []string{p("This link expires in 60 minutes. If you didn't ask to reset your password, you can ignore this email.",
			"Dieser Link gilt 60 Minuten. Wenn du das nicht angefordert hast, kannst du diese E-Mail ignorieren.")},
	}.Build()
}
