package services

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"

	"app/internal/billing"
)

// Billing holds the Mollie settings (docs/how-to/billing.md). Billing is on
// only when the API key is set; otherwise the Upgrade buttons say "Coming
// soon" and users:plan is the way to the paid plan.
type Billing struct {
	Enabled bool
	// Provider is the Mollie client for background work; Interactive the
	// same with short timeouts, for requests a person waits for. nil when
	// billing is off.
	Provider    billing.Provider
	Interactive billing.Provider
	// ActionTimeout bounds what one action of a person (upgrade, cancel,
	// keep, switch, payment method) waits for Mollie, every call together
	// (MOLLIE_ACTION_TIMEOUT, 20s): well within the route's 30 seconds.
	ActionTimeout time.Duration
	// PriceMonthly and PriceYearly are the plan's gross prices in EUR
	// (4.00 and 40.00 unless set). A new price applies to new
	// subscriptions only.
	PriceMonthly billing.Money
	PriceYearly  billing.Money
	// WebhookBase is the address Mollie calls the webhook at
	// (BILLING_WEBHOOK_BASE_URL, for a tunnel in development); empty means
	// APP_URL.
	WebhookBase string
	// Grace is how long a failed or charged-back payment may stay unpaid
	// before the subscription is cancelled and the plan drops to free.
	Grace time.Duration
	// Tax is how the receipts treat VAT: BILLING_TAX_MODE (small_business
	// by default, or vat) and the rates of the vat mode (vat_rates.json,
	// or BILLING_VAT_RATES_FILE).
	Tax billing.Tax
	// Business is who the receipts are from.
	Business Business
	// CustomerKey keys the idempotency keys sent to Mollie, so they are the
	// install's own (derived from APP_KEY).
	CustomerKey []byte
}

// Business is the seller's details on the receipts. Placeholders until the
// product owner sets them; production refuses billing without them.
type Business struct {
	Name    string
	Address string
	// TaxNumber is the Steuernummer; VATID the USt-IdNr. The receipts need
	// one of them.
	TaxNumber     string
	VATID         string
	Email         string
	ReceiptPrefix string
}

// Price returns the gross price of an interval.
func (b Billing) Price(interval billing.Interval) billing.Money {
	if interval == billing.Yearly {
		return b.PriceYearly
	}

	return b.PriceMonthly
}

// The plan's prices unless BILLING_PRICE_MONTHLY and BILLING_PRICE_YEARLY
// say otherwise (the product owner's, 2026-12-11).
const (
	DefaultPriceMonthly = "4.00"
	DefaultPriceYearly  = "40.00"
)

// businessNames are needed in production once billing is on (the receipts
// name the seller), as is one of BILLING_BUSINESS_TAX_NUMBER and
// BILLING_BUSINESS_VAT_ID.
var businessNames = []string{"BILLING_BUSINESS_NAME", "BILLING_BUSINESS_ADDRESS"}

// DefaultGrace is the grace after a failed payment.
const DefaultGrace = 7 * 24 * time.Hour

func newBilling(env *config.Env, app config.App) Billing {
	key := env.String("MOLLIE_API_KEY", "")
	b := Billing{
		WebhookBase: strings.TrimSuffix(env.String("BILLING_WEBHOOK_BASE_URL", ""), "/"),
		Grace:       env.Value("BILLING_GRACE", DefaultGrace, parseDays),
		Tax:         billing.Tax{Mode: env.Value("BILLING_TAX_MODE", billing.TaxSmallBusiness, billing.ParseTaxMode), Rates: billing.DefaultVATRates()},
		Business: Business{
			Name:          env.String("BILLING_BUSINESS_NAME", "NewsGeister (placeholder business name)"),
			Address:       env.String("BILLING_BUSINESS_ADDRESS", "Placeholder street 1, 10115 Berlin, Germany"),
			TaxNumber:     env.String("BILLING_BUSINESS_TAX_NUMBER", "00/000/00000 (placeholder)"),
			VATID:         env.String("BILLING_BUSINESS_VAT_ID", ""),
			Email:         env.String("BILLING_BUSINESS_EMAIL", ""),
			ReceiptPrefix: env.String("BILLING_RECEIPT_PREFIX", "NG-"),
		},
		CustomerKey: customerKey(app.Key),
	}
	if file := env.String("BILLING_VAT_RATES_FILE", ""); file != "" {
		b.Tax.Rates = env.Value("BILLING_VAT_RATES_FILE", b.Tax.Rates, readVATRates)
	}
	if key == "" {
		return b
	}
	b.PriceMonthly = env.Value("BILLING_PRICE_MONTHLY", mustEUR(DefaultPriceMonthly), parseEUR)
	b.PriceYearly = env.Value("BILLING_PRICE_YEARLY", mustEUR(DefaultPriceYearly), parseEUR)
	if b.PriceMonthly.Cents == 0 || b.PriceYearly.Cents == 0 {
		return b
	}
	apiBase := ""
	if app.Env != config.Production && strings.HasPrefix(key, "test_") {
		apiBase = env.String("MOLLIE_API_BASE", "")
	}
	b.Enabled = true
	client := billing.NewMollie(billing.MollieConfig{
		APIKey:  key,
		APIBase: apiBase,
		Timeout: env.Value("MOLLIE_TIMEOUT", 20*time.Second, time.ParseDuration),
		// A person waits for these: the upgrade, cancelling, keeping.
		InteractiveTimeout: env.Value("MOLLIE_INTERACTIVE_TIMEOUT", 10*time.Second, time.ParseDuration),
	})
	b.Provider, b.Interactive = client, client.Interactive()
	b.ActionTimeout = env.Value("MOLLIE_ACTION_TIMEOUT", 20*time.Second, time.ParseDuration)

	return b
}

func parseEUR(s string) (billing.Money, error) {
	m, err := billing.ParseMoney(s, "EUR")
	if err == nil && m.Cents < 100 {
		err = errors.New("a price below 1.00 EUR")
	}

	return m, err
}

func mustEUR(s string) billing.Money {
	m, err := parseEUR(s)
	if err != nil {
		panic(err)
	}

	return m
}

// parseDays reads "7d" or a Go duration ("168h").
func parseDays(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 {
			return 0, errors.New("not a number of days")
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}

	return time.ParseDuration(s)
}

func readVATRates(path string) (billing.VATRates, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return billing.VATRates{}, err
	}

	return billing.ParseVATRates(data)
}

func customerKey(appKey string) []byte {
	mac := hmac.New(sha256.New, []byte(appKey))
	mac.Write([]byte("newsgeister billing idempotency"))

	return mac.Sum(nil)
}

func missingNames(env *config.Env, names []string) []string {
	missing := []string{}
	for _, name := range names {
		if env.String(name, "") == "" {
			missing = append(missing, name)
		}
	}

	return missing
}

// CheckBilling refuses settings that would charge the wrong account or
// nobody. Everywhere: a key that isn't a Mollie API key, and a live key
// with MOLLIE_API_BASE (which sends the calls elsewhere), an unknown tax
// mode, and a price that isn't one. In production: billing set up halfway
// (a key without the seller's name, address and tax number or VAT ID for
// the receipts), MOLLIE_API_BASE at all, and a key that isn't a live key (a
// test key would hand out the paid plan for test-mode payments, which
// anyone can "pay" on Mollie's test checkout). Outside production: a live key, so
// that trying things out can never charge anyone. The errors name the
// variables, never their values.
func CheckBilling(env *config.Env, app config.App) error {
	key := env.String("MOLLIE_API_KEY", "")
	base := env.String("MOLLIE_API_BASE", "")
	live := strings.HasPrefix(key, "live_")
	var errs []error
	if key != "" && !live && !strings.HasPrefix(key, "test_") {
		errs = append(errs, errors.New("config: MOLLIE_API_KEY is not a Mollie API key (test_… or live_…)"))
	}
	if live && base != "" {
		errs = append(errs, errors.New("config: MOLLIE_API_BASE is set with a live key; a live key only ever talks to Mollie itself"))
	}
	if app.Env == config.Production {
		if key != "" && !live {
			errs = append(errs, errors.New("config: MOLLIE_API_KEY is not a live key (live_…); production only takes payments that are real"))
		}
		if key != "" {
			missing := missingNames(env, businessNames)
			if env.String("BILLING_BUSINESS_TAX_NUMBER", "") == "" && env.String("BILLING_BUSINESS_VAT_ID", "") == "" {
				missing = append(missing, "BILLING_BUSINESS_TAX_NUMBER (or BILLING_BUSINESS_VAT_ID)")
			}
			if len(missing) > 0 {
				errs = append(errs, fmt.Errorf("config: billing is set up halfway: the receipts need the seller's details; set %s, or unset MOLLIE_API_KEY",
					strings.Join(missing, ", ")))
			}
		}
		if base != "" {
			errs = append(errs, errors.New("config: MOLLIE_API_BASE is for tests and the local Mollie fake; production talks to Mollie itself"))
		}
	} else if live {
		errs = append(errs, errors.New("config: MOLLIE_API_KEY is a live key; outside production only test keys (test_…) are allowed"))
	}
	if v := env.String("BILLING_TAX_MODE", ""); v != "" {
		if _, err := billing.ParseTaxMode(v); err != nil {
			errs = append(errs, errors.New("config: BILLING_TAX_MODE is small_business or vat"))
		}
	}
	for _, name := range []string{"BILLING_PRICE_MONTHLY", "BILLING_PRICE_YEARLY"} {
		if v := env.String(name, ""); v != "" {
			if _, err := parseEUR(v); err != nil {
				errs = append(errs, fmt.Errorf("config: %s is not a price in EUR like 4.90 (at least 1.00)", name))
			}
		}
	}

	return errors.Join(errs...)
}
