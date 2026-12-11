package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/auth/social"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"

	"app/internal/domain"
	"app/services"
)

// User is a person with an account. Other people only ever see the handle
// (architecture §8.1), so everything else stays out of JSON: pages that show
// the email to its owner pass it on their own.
type User struct {
	ID              int64            `json:"id"`
	Handle          string           `json:"handle"`
	Email           string           `json:"-"`
	PendingEmail    *string          `json:"-"`
	EmailVerifiedAt *time.Time       `json:"-"`
	Password        *string          `json:"-"`
	RememberToken   *string          `json:"-"`
	Provider        *social.Provider `json:"-"`
	ProviderID      *string          `json:"-"`
	IsAdmin         bool             `json:"-" db:"is_admin,default"`
	// Plan is a cache of the plan (CurrentPlan), for lists and counts; the
	// plan itself is worked out from the three fields below when read.
	Plan              string                   `json:"-" db:",default"`
	PlanOverride      *string                  `json:"-"`
	PlanOverrideUntil *time.Time               `json:"-"`
	PlanPaidThrough   *time.Time               `json:"-"`
	Settings          db.JSON[domain.Settings] `json:"-"`
	// TermsVersion is the version of the terms the person accepted, and
	// TermsAcceptedAt when (internal/legal.CurrentTerms).
	TermsVersion    *string    `json:"-"`
	TermsAcceptedAt *time.Time `json:"-"`
	// DeletionRequestedAt is set when the person asked for their account
	// to be deleted; the job that deletes it runs right away.
	DeletionRequestedAt *time.Time `json:"-"`
	CreatedAt         time.Time                `json:"-"`
	UpdatedAt         time.Time                `json:"-"`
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

// CurrentPlan is the person's plan now, worked out from a plan set by hand
// (users:plan) and the end of what the payments at Mollie pay for, which
// the billing sync stores (domain.PlanAt). It asks neither Mollie nor
// whether billing is on, so a paid period ends on time whatever happens
// there. Features ask Entitlements instead.
func (u User) CurrentPlan(ctx context.Context) domain.Plan {
	override := ""
	if u.PlanOverride != nil {
		override = *u.PlanOverride
	}

	return domain.PlanAt(date.Now(ctx), override, u.PlanOverrideUntil, u.PlanPaidThrough)
}

// Entitlements are what the person's plan includes, with the configured
// agent limits.
func (u User) Entitlements(ctx context.Context) domain.Entitlements {
	return u.CurrentPlan(ctx).Entitlements(services.From(ctx).Agent.Caps)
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
