// Package billing talks to Stripe for the paid plan (architecture §2,
// docs/how-to/billing.md): customers, Checkout, the customer portal,
// subscriptions and prices through the official stripe-go library, and the
// verification of webhook events. It is framework-free; the app's billing
// package stores what it returns and decides the plan from it
// (domain.SubscriptionStatus.Plan).
package billing
