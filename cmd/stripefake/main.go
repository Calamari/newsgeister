// Command stripefake runs the fake Stripe account the tests use as a local
// server, for trying billing without Stripe keys: the API the app calls,
// pretend Checkout and portal pages, and signed webhook events posted to
// the app. Nothing is charged and nothing leaves the machine. It is a
// development tool; it is not built into bin/ and the app refuses its
// address (STRIPE_API_BASE) in production.
//
// Start it, put the printed lines into .env (APP_ENV=local), and restart
// the web server and the worker:
//
//	go run ./cmd/stripefake
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"app/internal/billing/stripefake"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:12111", "address to listen on")
	webhook := flag.String("webhook", "http://localhost:8000/stripe/webhook", "the app's webhook URL")
	secret := flag.String("secret", "whsec_local_fake", "the webhook signing secret")
	flag.Parse()

	// Made-up amounts, so nobody mistakes them for the real price.
	fake := stripefake.New(
		stripefake.Price{ID: "price_fake_monthly", Amount: 111, Currency: "eur", Interval: "month", TaxBehavior: "inclusive"},
		stripefake.Price{ID: "price_fake_yearly", Amount: 1111, Currency: "eur", Interval: "year", TaxBehavior: "inclusive"},
	)
	fake.Base = "http://" + *addr
	fake.WebhookURL = *webhook
	fake.WebhookSecret = *secret
	fake.AutoFlush = true

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf(`Fake Stripe on %s. Nothing is charged. For .env (APP_ENV=local):

STRIPE_SECRET=sk_test_fake
STRIPE_WEBHOOK_SECRET=%s
STRIPE_PRICE_MONTHLY=price_fake_monthly
STRIPE_PRICE_YEARLY=price_fake_yearly
STRIPE_API_BASE=%s

Events go to %s.
`, fake.Base, *secret, fake.Base, *webhook)

	server := &http.Server{Handler: fake.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
