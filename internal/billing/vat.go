package billing

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed vat_rates.json
var vatRatesJSON []byte

// VATRates are the VAT rates of the receipts, in basis points by country,
// from vat_rates.json: the standard rates of the EU countries (One-Stop
// Shop), and the default country for everyone else and for payments
// without any country evidence.
type VATRates struct {
	Default string           `json:"default"`
	Rates   map[string]int64 `json:"rates"`
}

// DefaultVATRates reads the vat_rates.json built into the app.
func DefaultVATRates() VATRates {
	r, err := ParseVATRates(vatRatesJSON)
	if err != nil {
		panic(fmt.Sprintf("billing: vat_rates.json: %v", err))
	}

	return r
}

// ParseVATRates reads a rates file in the format of vat_rates.json (a
// replacement given with BILLING_VAT_RATES_FILE).
func ParseVATRates(data []byte) (VATRates, error) {
	var r VATRates
	if err := json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	if _, ok := r.Rates[r.Default]; !ok || len(r.Default) != 2 {
		return r, fmt.Errorf("the default country %q has no rate", r.Default)
	}
	for country, rate := range r.Rates {
		if len(country) != 2 || country != strings.ToUpper(country) || rate < 0 || rate >= 10000 {
			return r, fmt.Errorf("the rate of %q is invalid", country)
		}
	}

	return r, nil
}

// VAT is the tax in a gross amount.
type VAT struct {
	// Country is the country whose rate applies; Evidence says where it
	// came from (billing, card, account, detected or default).
	Country  string `json:"country"`
	Evidence string `json:"evidence"`
	// RateBasisPoints: 1900 is 19 %.
	RateBasisPoints int64 `json:"rateBasisPoints"`
	Net             Money `json:"net"`
	Tax             Money `json:"tax"`
}

// For works out the VAT in a payment's gross amount, from the best country
// evidence the payment has: the billing address, the card's country, the
// bank account's country, the country the provider detected; the default
// country without any. A country outside the table (outside the EU) is
// recorded with the default country's rate: whether those sales carry
// German VAT is one of the questions for the tax adviser.
func (r VATRates) For(p Payment) VAT {
	country, evidence := r.Default, "default"
	for _, c := range []struct{ code, evidence string }{
		{p.BillingCountry, "billing"}, {p.CardCountry, "card"}, {p.AccountCountry, "account"}, {p.DetectedCountry, "detected"},
	} {
		if code := strings.ToUpper(c.code); code != "" {
			country, evidence = code, c.evidence
			break
		}
	}
	rate, ok := r.Rates[country]
	if !ok {
		rate = r.Rates[r.Default]
	}
	// The tax in the gross amount, rounded half up to the cent; the net
	// amount is the rest.
	tax := (p.Amount.Cents*rate*2 + (10000 + rate)) / ((10000 + rate) * 2)

	return VAT{Country: country, Evidence: evidence, RateBasisPoints: rate,
		Net: Money{Cents: p.Amount.Cents - tax, Currency: p.Amount.Currency}, Tax: Money{Cents: tax, Currency: p.Amount.Currency}}
}

// FormatRate writes a rate in basis points as a percentage: "19 %",
// "25.5 %".
func FormatRate(basisPoints int64) string {
	whole, frac := basisPoints/100, basisPoints%100
	if frac == 0 {
		return fmt.Sprintf("%d %%", whole)
	}
	s := strings.TrimRight(fmt.Sprintf("%d.%02d", whole, frac), "0")

	return s + " %"
}
