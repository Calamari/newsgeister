// Package billing is the payment provider side of the paid plan
// (architecture §2 and §9, docs/how-to/billing.md, ADR 0008): the Provider
// interface the app's billing package talks to, its Mollie implementation
// (a thin client over net/http), the rules that turn a person's payments
// and subscriptions into a paid-through date and a plan (Standing), and
// the VAT table of the receipts. It is framework-free; the app stores what
// it returns.
package billing
