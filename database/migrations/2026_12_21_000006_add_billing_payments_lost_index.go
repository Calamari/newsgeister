package migrations

import (
	"context"

	"go.laravel.com/db"
)

// The yearly totals on /admin/people sum the receipts and take off what
// was refunded or charged back; only the few payments that lost money are
// joined, through this index.
func addBillingPaymentsLostIndex(ctx context.Context) error {
	_, err := db.Exec(ctx, `create index billing_payments_lost_index on billing_payments (provider, provider_payment_id)
		where refunded_cents > 0 or charged_back_cents > 0`)

	return err
}
