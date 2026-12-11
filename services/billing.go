package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/config"

	"app/internal/billing"
)

// Billing holds the Stripe settings (docs/how-to/billing.md). Billing is on
// only when the secret key, the webhook secret and both prices are set;
// otherwise the Upgrade buttons say "Coming soon" and users:plan is the way
// to the paid plan.
type Billing struct {
	Enabled bool
	// Stripe is the API client; nil when billing is off.
	Stripe *billing.Client
	// WebhookSecret verifies the events posted to /stripe/webhook.
	WebhookSecret string
	// PriceMonthly and PriceYearly name the Stripe prices of the paid plan:
	// a lookup key (a new price takes it over in the dashboard, no deploy
	// needed) or a Price id (price_…). The amounts the app shows come from
	// Stripe.
	PriceMonthly string
	PriceYearly  string
	// PriceTTL is how long the amounts read from Stripe are fresh; they
	// are served for up to a day while being read again in the background.
	PriceTTL time.Duration
	// TermsConsent makes Checkout ask for consent to the terms of service,
	// which needs the terms URL in Stripe's public details.
	TermsConsent bool
	// Test is true for a test-mode key; the admin's dashboard links then go
	// to the test dashboard.
	Test bool
	// CustomerKey keys the idempotency keys of the Stripe customers, so
	// they are the install's own (derived from APP_KEY).
	CustomerKey []byte
}

// billingNames are the variables that billing needs together.
var billingNames = []string{"STRIPE_SECRET", "STRIPE_WEBHOOK_SECRET", "STRIPE_PRICE_MONTHLY", "STRIPE_PRICE_YEARLY"}

func newBilling(env *config.Env, app config.App) Billing {
	secret := env.String("STRIPE_SECRET", "")
	b := Billing{
		WebhookSecret: env.String("STRIPE_WEBHOOK_SECRET", ""),
		PriceMonthly:  env.String("STRIPE_PRICE_MONTHLY", ""),
		PriceYearly:   env.String("STRIPE_PRICE_YEARLY", ""),
		PriceTTL:      env.Value("STRIPE_PRICE_TTL", time.Hour, time.ParseDuration),
		TermsConsent:  env.Bool("STRIPE_TERMS_CONSENT", false),
		Test:          isTestKey(secret),
		CustomerKey:   customerKey(app.Key),
	}
	if missing := missingBilling(env); len(missing) > 0 {
		if len(missing) < len(billingNames) {
			slog.Warn("Billing is off: some Stripe settings are missing.", "missing", strings.Join(missing, ", "))
		}
		return b
	}
	apiBase := ""
	if app.Env != config.Production {
		apiBase = env.String("STRIPE_API_BASE", "")
	}
	b.Enabled = true
	b.Stripe = billing.NewClient(billing.Config{
		SecretKey: secret,
		APIBase:   apiBase,
		Timeout:   env.Value("STRIPE_TIMEOUT", 20*time.Second, time.ParseDuration),
		// A person waits for these: Checkout, the portal, cancelling.
		InteractiveTimeout: env.Value("STRIPE_INTERACTIVE_TIMEOUT", 10*time.Second, time.ParseDuration),
	})

	return b
}

func customerKey(appKey string) []byte {
	mac := hmac.New(sha256.New, []byte(appKey))
	mac.Write([]byte("newsgeister stripe customer idempotency"))

	return mac.Sum(nil)
}

func missingBilling(env *config.Env) []string {
	missing := []string{}
	for _, name := range billingNames {
		if env.String(name, "") == "" {
			missing = append(missing, name)
		}
	}

	return missing
}

func isTestKey(key string) bool {
	return strings.HasPrefix(key, "sk_test_") || strings.HasPrefix(key, "rk_test_")
}

// CheckBilling refuses settings that would charge the wrong account or
// nobody: in production, billing set up halfway and STRIPE_API_BASE (which
// sends Stripe calls elsewhere); outside production, a live key, so that
// trying things out can never charge a real card. The errors name the
// variables, never their values.
func CheckBilling(env *config.Env, app config.App) error {
	secret := env.String("STRIPE_SECRET", "")
	var errs []error
	if app.Env == config.Production {
		if missing := missingBilling(env); len(missing) > 0 && len(missing) < len(billingNames) {
			errs = append(errs, fmt.Errorf("config: billing is set up halfway; set %s too, or none of %s",
				strings.Join(missing, ", "), strings.Join(billingNames, ", ")))
		}
		if env.String("STRIPE_API_BASE", "") != "" {
			errs = append(errs, errors.New("config: STRIPE_API_BASE is for tests and the local Stripe fake; production talks to Stripe itself"))
		}
	} else if secret != "" && !isTestKey(secret) {
		errs = append(errs, errors.New("config: STRIPE_SECRET is not a test-mode key (sk_test_ or rk_test_); live keys are for production only"))
	}
	if secret != "" && !strings.HasPrefix(secret, "sk_") && !strings.HasPrefix(secret, "rk_") {
		errs = append(errs, errors.New("config: STRIPE_SECRET is not a Stripe secret key (sk_… or rk_…); the publishable key goes in STRIPE_KEY"))
	}

	return errors.Join(errs...)
}
