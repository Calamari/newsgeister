// Command molliefake runs the fake Mollie account the tests use as a local
// server, for trying billing without a Mollie key: the API the app calls,
// a pretend hosted checkout, a pretend dashboard page per customer (to make
// the next subscription payment succeed or fail, or charge one back), and
// webhook calls that carry only the payment's id, as Mollie's do. Nothing
// is charged and nothing leaves the machine. It is a development tool; it
// is not built into bin/ and the app refuses its address (MOLLIE_API_BASE)
// in production and with a live key.
//
// Start it, put the printed lines into .env (APP_ENV=local), and restart
// the web server and the worker:
//
//	go run ./cmd/molliefake
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"app/internal/billing/molliefake"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:12112", "address to listen on")
	cancelable := flag.Bool("cancelable", true, "whether an open payment can be cancelled (Mollie allows it for some methods only); false plays a card checkout that can still be paid after the app gave up on it")
	flag.Parse()

	fake := molliefake.New()
	fake.Base = "http://" + *addr
	fake.AutoFlush = true
	fake.CancelableOpen = *cancelable
	fake.RenewEarly = true

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf(`Fake Mollie on %s. Nothing is charged. For .env (APP_ENV=local):

MOLLIE_API_KEY=test_fake
MOLLIE_API_BASE=%s/v2

The prices are the configured ones (4.00 and 40.00 EUR unless
BILLING_PRICE_MONTHLY and BILLING_PRICE_YEARLY say otherwise). The fake
calls the webhook URL the app gives with each payment, so the app's APP_URL
(or BILLING_WEBHOOK_BASE_URL) must be reachable from here.
`, fake.Base, fake.Base)

	server := &http.Server{Handler: fake.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
