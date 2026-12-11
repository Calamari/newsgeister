// Package accounts holds what sign-up, social login and Settings share about
// a person's account: the handle rules and their availability, creating an
// account and renaming a handle.
package accounts

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/legal"
	"app/models"
	"app/services"
)

// ErrHandleTaken is a handle someone has, or that is reserved for its former
// owner.
var ErrHandleTaken = errors.New("This handle is taken.")

// TermsMessage is the error of a sign-up without "I accept the terms".
const TermsMessage = "Please accept the terms to create an account."

// HandleRule checks a handle against the rules (length, characters, reserved
// words) and that nobody but userID has or holds it. A new account passes 0.
func HandleRule(userID int64) validation.Rule {
	return handleRule{userID: userID}
}

type handleRule struct{ userID int64 }

func (h handleRule) Validate(ctx context.Context, field validation.Field) error {
	if err := CheckHandle(ctx, domain.NormalizeHandle(field.String()), h.userID); err != nil {
		if errors.Is(err, ErrHandleTaken) || isRuleError(err) {
			return field.Fail(err.Error())
		}
		return err
	}

	return nil
}

func isRuleError(err error) bool {
	return errors.Is(err, domain.ErrHandleLength) || errors.Is(err, domain.ErrHandleChars) || errors.Is(err, domain.ErrHandleReserved)
}

// CheckHandle returns why a normalized handle can't be userID's: a rule it
// breaks, ErrHandleTaken, or a database error.
func CheckHandle(ctx context.Context, handle string, userID int64) error {
	if err := domain.CheckHandle(handle); err != nil {
		return err
	}

	taken, err := db.Table("users").WhereEq("handle", handle).WhereNe("id", userID).Exists(ctx)
	if err != nil {
		return err
	}
	if !taken {
		// A deleted account's handle is reserved for no one (user_id null).
		err = db.From(ctx).QueryRowContext(ctx, `select exists (select from handle_reservations
			where handle = $1 and user_id is distinct from $2 and reserved_until > $3)`,
			handle, userID, date.Now(ctx)).Scan(&taken)
		if err != nil {
			return err
		}
	}
	if taken {
		return ErrHandleTaken
	}

	return nil
}

// NewAccount is what an account starts with. Password is the hash, nil for a
// social login; VerifiedAt is set when the email is known to be the person's.
type NewAccount struct {
	Handle     string
	Email      string
	Password   *string
	VerifiedAt *time.Time
	Provider   *social.Provider
	ProviderID *string
	// TermsAccepted records that the person ticked "I accept the terms"
	// (internal/legal.CurrentTerms) at sign-up.
	TermsAccepted bool
}

// Create creates the account with the default settings. A handle someone
// took meanwhile is a validation error; an email that has an account is
// ErrEmailTaken, which callers must not show as such.
func Create(ctx context.Context, a NewAccount) (*models.User, error) {
	user := models.User{
		Handle:          domain.NormalizeHandle(a.Handle),
		Email:           a.Email,
		EmailVerifiedAt: a.VerifiedAt,
		Password:        a.Password,
		Provider:        a.Provider,
		ProviderID:      a.ProviderID,
		Settings:        db.JSON[domain.Settings]{V: domain.DefaultSettings()},
	}
	if a.TermsAccepted {
		version, now := legal.CurrentTerms.Version, date.Now(ctx)
		user.TermsVersion, user.TermsAcceptedAt = &version, &now
	}
	if err := CheckHandle(ctx, user.Handle, 0); err != nil {
		return nil, handleError(err)
	}

	// In a savepoint, so a taken handle or address doesn't abort the
	// caller's transaction (sign-up through an invite runs in one).
	err := db.Transaction(ctx, func(ctx context.Context) error { return model.Create(ctx, &user) })
	if db.IsUniqueViolation(err) {
		taken, lookupErr := db.Table("users").WhereEq("handle", user.Handle).Exists(ctx)
		if lookupErr == nil && taken {
			return nil, invalid("handle", ErrHandleTaken.Error())
		}
		return nil, ErrEmailTaken
	}
	if err != nil {
		return nil, err
	}
	// Invites are matched by the address's keyed hash (architecture §8.4).
	key := services.From(ctx).Social.EmailKey
	if _, err := db.Exec(ctx, "update users set email_hmac = $1 where id = $2", domain.EmailHMAC(key, user.Email), user.ID); err != nil {
		return nil, err
	}

	return &user, nil
}

// RenameEvery is how often a person may change their handle.
const RenameEvery = 24 * time.Hour

// Rename gives the user a new handle and keeps the old one reserved for them
// for domain.HandleReservedFor.
func Rename(ctx context.Context, user *models.User, handle string) error {
	handle = domain.NormalizeHandle(handle)
	if handle == user.Handle {
		return nil
	}
	if err := CheckHandle(ctx, handle, user.ID); err != nil {
		return handleError(err)
	}
	// Every rename holds the old handle for HandleReservedFor, so renaming
	// at will could hold many.
	renamedRecently, err := db.Table("handle_reservations").
		WhereEq("user_id", user.ID).
		Where("reserved_until", ">", date.Now(ctx).Add(domain.HandleReservedFor-RenameEvery)).
		Exists(ctx)
	if err != nil {
		return err
	}
	if renamedRecently {
		return invalid("handle", "You can change your handle once a day.")
	}
	old := user.Handle

	return db.Transaction(ctx, func(ctx context.Context) error {
		until := date.Now(ctx).Add(domain.HandleReservedFor)
		if _, err := db.Exec(ctx, `
			insert into handle_reservations (handle, user_id, reserved_until) values ($1, $2, $3)
			on conflict (handle) do update set user_id = excluded.user_id, reserved_until = excluded.reserved_until`,
			old, user.ID, until); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `delete from handle_reservations where handle = $1`, handle); err != nil {
			return err
		}

		err := model.Update(ctx, user, db.Values{"handle": handle})
		if db.IsUniqueViolation(err) {
			return invalid("handle", ErrHandleTaken.Error())
		}

		return err
	})
}

func handleError(err error) error {
	if errors.Is(err, ErrHandleTaken) || isRuleError(err) {
		return invalid("handle", err.Error())
	}

	return err
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

// SocialProviders are the social logins this instance has keys for, in the
// order the sign-in page offers them.
func SocialProviders(ctx context.Context) []social.Provider {
	cfg := config.From(ctx).Social
	providers := []social.Provider{}
	if cfg.Google != nil {
		providers = append(providers, social.Google)
	}
	if cfg.GitHub != nil {
		providers = append(providers, social.GitHub)
	}
	if cfg.Microsoft != nil {
		providers = append(providers, social.Microsoft)
	}

	return providers
}
