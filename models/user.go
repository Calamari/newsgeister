package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/mail"

	"app/internal/domain"
	"app/services"
)

// User is a person with an account. Other people only ever see the handle
// (architecture §8.1), so everything else stays out of JSON: pages that show
// the email to its owner pass it on their own.
type User struct {
	ID              int64                    `json:"id"`
	Handle          string                   `json:"handle"`
	Email           string                   `json:"-"`
	PendingEmail    *string                  `json:"-"`
	EmailVerifiedAt *time.Time               `json:"-"`
	Password        *string                  `json:"-"`
	RememberToken   *string                  `json:"-"`
	Provider        *social.Provider         `json:"-"`
	ProviderID      *string                  `json:"-"`
	IsAdmin         bool                     `json:"-" db:"is_admin,default"`
	Plan            string                   `json:"-" db:",default"`
	Settings        db.JSON[domain.Settings] `json:"-"`
	CreatedAt       time.Time                `json:"-"`
	UpdatedAt       time.Time                `json:"-"`
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	if u.Password == nil {
		return ""
	}

	return *u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

func (u User) HasVerifiedEmail() bool {
	return u.EmailVerifiedAt != nil
}

func (u User) EmailForVerification() string {
	return u.Email
}

func (u User) MailAddress() mail.Address {
	return mail.Address{Name: "@" + u.Handle, Email: u.Email}
}

// CurrentPlan is the person's plan; it reads the column, which only billing
// (from the Stripe subscription) and users:plan write. Features ask
// Entitlements instead.
func (u User) CurrentPlan() domain.Plan {
	plan, _ := domain.ParsePlan(u.Plan)

	return plan
}

// Entitlements are what the person's plan includes, with the configured
// agent limits.
func (u User) Entitlements(ctx context.Context) domain.Entitlements {
	return u.CurrentPlan().Entitlements(services.From(ctx).Agent.Caps)
}

// StreamSettings are the person's settings with defaults filled in.
func (u User) StreamSettings() domain.Settings {
	return u.Settings.V.Resolved()
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}

// AccessAdmin lets admins into /admin.
func AccessAdmin() auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user.IsAdmin)
	}
}
