package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The tax mode of each payment and receipt (BILLING_TAX_MODE): under the
// small business rule (§ 19 UStG) no VAT is charged and the receipt says
// so; in the vat mode it carries the VAT. A receipt keeps the mode it was
// written in when the setting changes later. The index serves the yearly
// totals on /admin/people (payments to other EU countries).
func addBillingTaxMode(ctx context.Context) error {
	for _, statement := range []string{
		`alter table billing_payments add column tax_mode text`,
		`alter table billing_receipts add column tax_mode text not null default 'vat'`,
		`create index billing_payments_paid_index on billing_payments (paid_at) where period_start is not null`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}
