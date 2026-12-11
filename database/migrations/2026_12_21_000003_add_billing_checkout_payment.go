package migrations

import (
	"context"

	"go.laravel.com/db"
)

// billing_customers.checkout_payment_id is the first payment the person was
// last sent to Mollie's checkout for. Back from the checkout, Settings asks
// about that payment, not the newest one stored: the new payment is only
// stored once a sync has read it, and until then the newest stored one may
// be an earlier checkout left unpaid.
func addBillingCheckoutPayment(ctx context.Context) error {
	_, err := db.Exec(ctx, `alter table billing_customers add column checkout_payment_id text`)

	return err
}
