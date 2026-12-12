// Command loadcheck is the load check of docs/how-to/load-check.md: it
// seeds a database of production size, stands in for the internet the app
// would reach (feeds, articles, the scorer and the embeddings API), plays
// people using the site, and starts a morning digest peak. It is a
// development tool: it is not built into bin/ or the image, and it never
// calls a model or a paid API.
//
//	go run ./cmd/loadcheck seed -database-url postgres://…/newsgeister_load
//	go run ./cmd/loadcheck fake -addr :8080
//	go run ./cmd/loadcheck run -base http://127.0.0.1:18080 -users 200
//	go run ./cmd/loadcheck peak -database-url postgres://…/newsgeister_load
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: loadcheck seed|fake|run|peak [flags]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	flags := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	var shape Shape
	flags.IntVar(&shape.Sources, "sources", 2000, "sources")
	flags.IntVar(&shape.Items, "items", 1_500_000, "items over the days")
	flags.IntVar(&shape.Days, "days", 90, "days of items")
	flags.IntVar(&shape.People, "people", 5000, "people")
	flags.IntVar(&shape.Hosts, "hosts", 200, "hosts the feeds are spread over")
	flags.StringVar(&shape.FeedBase, "feed-base", "http://h%d.feeds.test:8080", "the feeds' address; %d is the host number")
	databaseURL := flags.String("database-url", os.Getenv("LOADCHECK_DATABASE_URL"), "the load check's own database")

	var err error
	switch os.Args[1] {
	case "seed":
		emailKey := flags.String("email-hmac-key", os.Getenv("EMAIL_HMAC_KEY"), "the app's EMAIL_HMAC_KEY")
		_ = flags.Parse(os.Args[2:])
		if *databaseURL == "" || *emailKey == "" {
			log.Fatal("seed needs -database-url and -email-hmac-key")
		}
		err = seed(ctx, *databaseURL, shape, []byte(*emailKey))
	case "fake":
		f := &fake{shape: shape, Start: time.Now()}
		addr := flags.String("addr", "127.0.0.1:8080", "address to listen on")
		flags.Float64Var(&f.Speed, "speed", 4, "how much faster than in the seed the feeds publish")
		flags.DurationVar(&f.ScoreDelay, "score-delay", 50*time.Millisecond, "how long the scorer takes per article")
		_ = flags.Parse(os.Args[2:])
		log.Printf("Fake feeds, scorer and embeddings on %s.", *addr)
		server := &http.Server{Addr: *addr, Handler: f.handler(), ReadHeaderTimeout: 10 * time.Second}
		go func() {
			<-ctx.Done()
			_ = server.Close()
		}()
		if err = server.ListenAndServe(); err == http.ErrServerClosed {
			err = nil
		}
	case "run":
		rn := &run{}
		flags.StringVar(&rn.Base, "base", "http://127.0.0.1:18080", "the site's address (APP_URL)")
		flags.IntVar(&rn.Users, "users", 50, "people using the site at once")
		flags.IntVar(&rn.Offset, "offset", 0, "first seeded person to sign in as")
		flags.DurationVar(&rn.Duration, "duration", 5*time.Minute, "how long to measure")
		flags.DurationVar(&rn.Ramp, "ramp", time.Minute, "how long people take to arrive (not measured)")
		flags.DurationVar(&rn.ThinkMin, "think-min", time.Second, "shortest wait between two clicks")
		flags.DurationVar(&rn.ThinkMax, "think-max", 4*time.Second, "longest wait between two clicks")
		flags.Float64Var(&rn.GuestShare, "guests", 0.2, "share of visitors who aren't signed in")
		flags.IntVar(&rn.VisitMin, "visit-min", 30, "fewest clicks of a reader's visit")
		flags.IntVar(&rn.VisitMax, "visit-max", 90, "most clicks of a reader's visit")
		flags.IntVar(&rn.Sessions, "sessions", 0, "readers to sign in before the measurement (default: enough for the run)")
		_ = flags.Parse(os.Args[2:])
		rn.People = shape.People
		if rn.Sessions == 0 {
			// One visit per reader, with room to spare: a visit takes about
			// (VisitMin+VisitMax)/2 clicks of (ThinkMin+ThinkMax)/2.
			visit := time.Duration(rn.VisitMin+rn.VisitMax) / 2 * (rn.ThinkMin + rn.ThinkMax) / 2
			rn.Sessions = min(rn.People, int(float64(rn.Users)*(1+float64(rn.Ramp+rn.Duration)/float64(visit))*1.5))
		}
		err = rn.start(ctx)
	case "peak":
		_ = flags.Parse(os.Args[2:])
		if *databaseURL == "" {
			log.Fatal("peak needs -database-url")
		}
		err = peak(ctx, *databaseURL)
	default:
		log.Fatalf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}
