package accounts

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/billing"
	"app/internal/domain"
	"app/legal"
	"app/limits"
	"app/models"
	"app/services"
)

// EmailChangeLifetime is how long the link to a new address works.
const EmailChangeLifetime = time.Hour

// ErrEmailTaken means the address of an email change belongs to another
// account by the time its link is opened.
var ErrEmailTaken = errors.New("This address belongs to another account.")

// AddressInUse tells the owner of an address that someone tried to use it
// for an account, without giving anything away to that someone.
type AddressInUse struct {
	// Attempt says what was tried: AttemptSignUp or AttemptEmailChange.
	Attempt  string
	LoginURL string
	ResetURL string
	Language string
}

// What someone tried with an address in use.
const (
	AttemptSignUp      = "create an account"
	AttemptEmailChange = "move an account to"
)

func (m AddressInUse) Build() mail.Message {
	if m.Language == "de" {
		attempt := "ein Konto anzulegen"
		if m.Attempt == AttemptEmailChange {
			attempt = "ein Konto darauf umzuziehen"
		}
		return mail.Message{
			Subject: "Jemand wollte deine Adresse bei NewsGeister verwenden",
			Text: fmt.Sprintf(`Jemand hat versucht, mit dieser E-Mail-Adresse bei NewsGeister %s. Sie gehört schon zu deinem Konto, darum hat sich nichts geändert.

Wenn du das warst, melde dich an: %s
Passwort vergessen? %s

Wenn du es nicht warst, kannst du diese E-Mail ignorieren.`, attempt, m.LoginURL, m.ResetURL),
		}
	}

	return mail.Message{
		Subject: "Someone tried to use your address on NewsGeister",
		Text: fmt.Sprintf(`Someone tried to %s with this email address on NewsGeister. It already belongs to your account, so nothing has changed.

If it was you, sign in: %s
Forgot your password? %s

If it wasn't you, you can ignore this email.`, m.Attempt, m.LoginURL, m.ResetURL),
	}
}

// EmailChangeLink asks the owner of a new address to confirm it.
type EmailChangeLink struct {
	Handle   string
	URL      string
	Language string
}

func (m EmailChangeLink) Build() mail.Message {
	minutes := int(EmailChangeLifetime.Minutes())
	if m.Language == "de" {
		return mail.Message{
			Subject: "Bestätige deine neue E-Mail-Adresse",
			Text: fmt.Sprintf(`@%s möchte diese Adresse für das eigene NewsGeister-Konto verwenden. Öffne diesen Link, um sie zu bestätigen; er gilt %d Minuten:

%s

Bis dahin behält das Konto seine bisherige Adresse. Wenn du das nicht angefordert hast, kannst du diese E-Mail ignorieren.`,
				m.Handle, minutes, m.URL),
		}
	}

	return mail.Message{
		Subject: "Confirm your new email address",
		Text: fmt.Sprintf(`@%s asked to use this address for their NewsGeister account. Open this link to confirm it; it works for %d minutes:

%s

Until then, the account keeps its current address. If you didn't ask for this, you can ignore this email.`,
			m.Handle, minutes, m.URL),
	}
}

// EmailInUse reports whether an account has the address.
func EmailInUse(ctx context.Context, email string) (bool, error) {
	return db.Table("users").WhereEq("email", strings.ToLower(email)).Exists(ctx)
}

// NotifyAddressInUse mails the owner of email that someone tried to use it,
// within the address's limits (limits.AddressInUse) so the note can't be
// used to flood them.
func NotifyAddressInUse(ctx context.Context, email, attempt string) error {
	if !limits.Recipient(ctx, limits.AddressInUse, email) {
		return nil
	}
	login, err := urls.Route(ctx, "login")
	if err != nil {
		return err
	}
	reset, err := urls.Route(ctx, "password.request")
	if err != nil {
		return err
	}

	return mail.To(mail.Addr(email)).OnQueue(MailQueue).Queue(ctx, AddressInUse{Attempt: attempt, LoginURL: login, ResetURL: reset, Language: legal.Lang(ctx)})
}

// RequestEmailChange keeps email as the user's pending address and mails it
// a link that confirms it. The current address stays in use until then. An
// address that belongs to another account is kept pending all the same and
// its owner is told instead, so the answer gives nothing away.
func RequestEmailChange(ctx context.Context, user *models.User, email string) error {
	email = strings.ToLower(email)
	if email == user.Email {
		return model.Update(ctx, user, db.Values{"pending_email": nil})
	}
	if err := model.Update(ctx, user, db.Values{"pending_email": email}); err != nil {
		return err
	}

	taken, err := EmailInUse(ctx, email)
	if err != nil {
		return err
	}
	if taken {
		return NotifyAddressInUse(ctx, email, AttemptEmailChange)
	}

	if !limits.Recipient(ctx, limits.EmailChangeLinks, email) {
		return nil
	}
	link, err := urls.TemporarySignedRoute(ctx, "email-changes.show", EmailChangeLifetime,
		"user", user.ID, "hash", emailKey(email))
	if err != nil {
		return err
	}

	return mail.To(mail.Addr(email)).OnQueue(MailQueue).Queue(ctx, EmailChangeLink{Handle: user.Handle, URL: link, Language: legal.Lang(ctx)})
}

// ConfirmEmailChange makes the user's pending address their email, if hash
// is that address's. It reports false for a link to an address that is no
// longer pending.
func ConfirmEmailChange(ctx context.Context, user *models.User, hash string) (bool, error) {
	if user.PendingEmail == nil || subtle.ConstantTimeCompare([]byte(emailKey(*user.PendingEmail)), []byte(hash)) != 1 {
		return false, nil
	}

	err := model.Update(ctx, user, db.Values{
		"email": *user.PendingEmail, "pending_email": nil, "email_verified_at": date.Now(ctx),
	})
	if db.IsUniqueViolation(err) {
		return false, ErrEmailTaken
	}
	if err != nil {
		return false, err
	}
	// Invites are matched by the address's keyed hash (architecture §8.4).
	if _, err = db.Exec(ctx, "update users set email_hmac = $1 where id = $2",
		domain.EmailHMAC(services.From(ctx).Social.EmailKey, user.Email), user.ID); err != nil {
		return false, err
	}
	// Mollie's customer gets the new address too (the app's receipts go to it anyway).
	err = billing.EmailChanged(ctx, user.ID)

	return err == nil, err
}

func emailKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(email)))

	return hex.EncodeToString(sum[:])
}

// SocialConfirmedKey is the session key that holds when a person without a
// password last signed in again with their provider, which an email change
// needs within SocialConfirmationWindow.
// SocialConfirmingKey marks the session while the person is away at the
// provider for that.
const (
	SocialConfirmedKey       = "accounts.social_confirmed_at"
	SocialConfirmingKey      = "accounts.social_confirming"
	SocialConfirmationWindow = 15 * time.Minute
)

// EmailCheck says how a person proves it is them before changing their
// email: their current password, or, for an account with only a social
// login, signing in with the provider again.
type EmailCheck struct {
	Password bool `json:"password"`
	// Provider is the social login to sign in with again, Confirmed whether
	// they did within the window.
	Provider  string `json:"provider,omitempty"`
	Confirmed bool   `json:"confirmed"`
}

func EmailCheckFor(r *web.Request, user *models.User) EmailCheck {
	if user.Password != nil || user.Provider == nil {
		return EmailCheck{Password: true}
	}

	return EmailCheck{Provider: string(*user.Provider), Confirmed: SociallyConfirmed(r)}
}

// SociallyConfirmed reports whether the person signed in again with their
// provider within SocialConfirmationWindow.
func SociallyConfirmed(r *web.Request) bool {
	at, ok := r.Session().Value[time.Time](SocialConfirmedKey)

	return ok && date.Now(r).Sub(at) < SocialConfirmationWindow
}

// SignUpKey is the session key that remembers a sign-up until its link is
// opened, for the "check your email" page.
const SignUpKey = "accounts.sign_up"

// SignUp is a sign-up in this session. UserID is 0 when the email already
// had an account (nothing was created).
type SignUp struct {
	Email  string `json:"email"`
	UserID int64  `json:"user_id"`
}
