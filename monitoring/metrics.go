package monitoring

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/admin"
	"app/metrics"
	"app/services"
)

// Ticks start the metrics endpoint in every long-running process (web,
// workers) where METRICS_ADDR is set, and keep the database's numbers up
// to date in the web process.
var Ticks = []laravel.Tick{
	{Name: "monitoring.metrics", Every: time.Minute, Immediately: true, Run: serveOnce},
	{
		Name: "monitoring.database", Every: DatabaseEvery, Immediately: true,
		When: func(h laravel.Host) bool { return h.IsServer() },
		Run:  readDatabase,
	},
}

// DatabaseEvery is how often the web process reads the queues and the
// day's numbers into the metrics: a scrape then costs the database
// nothing, however often it comes.
const DatabaseEvery = 15 * time.Second

var serving sync.Once

func serveOnce(ctx context.Context) error {
	m := services.From(ctx).Metrics
	if m.Addr == "" {
		return nil
	}
	serving.Do(func() {
		server := &http.Server{Addr: m.Addr, Handler: Handler(m.Token), ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
		go func() {
			slog.InfoContext(ctx, "Serving metrics.", "addr", m.Addr, "token", m.Token != "")
			if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.ErrorContext(ctx, "The metrics endpoint stopped.", "addr", m.Addr, "error", err)
			}
		}()
	})

	return nil
}

// Handler serves the process's metrics at /metrics, behind the bearer
// token when one is set.
func Handler(token string) http.Handler {
	mux := http.NewServeMux()
	metricsHandler := promhttp.HandlerFor(metrics.Registry, promhttp.HandlerOpts{Timeout: 10 * time.Second})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, "Unauthorized.", http.StatusUnauthorized)
				return
			}
		}
		metricsHandler.ServeHTTP(w, r)
	})

	return mux
}

// The database's numbers, read every DatabaseEvery by the web process.
var (
	queueWaiting = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_queue_waiting", Help: "Jobs a worker can take now, per queue.",
	}, []string{"queue"})
	queueRunning = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_queue_running", Help: "Jobs a worker holds, per queue.",
	}, []string{"queue"})
	queueOldest = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_queue_oldest_wait_seconds", Help: "How long the oldest waiting job has been due, per queue.",
	}, []string{"queue"})
	queueOldestLimit = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_queue_max_wait_seconds", Help: "How long the oldest job of the queue may wait before /admin warns.",
	}, []string{"queue"})
	jobsFailed = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "newsgeister_jobs_failed_24h", Help: "Jobs failed in the last 24 hours.",
	})
	sourcesFetched = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_sources_fetched_1h", Help: "Sources fetched in the last hour, by the outcome of their last fetch (ok, failed).",
	}, []string{"result"})
	sourcesFailing = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "newsgeister_sources_failing", Help: "Sources marked failing.",
	})
	modelSpend = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "newsgeister_model_spend_today_usd", Help: "What the model calls of the current UTC day cost, in US dollars.",
	})
	digests = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_digests_24h", Help: "Morning digests in the last 24 hours, by status (sent, failed).",
	}, []string{"status"})
	mailToday = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_mail_today", Help: "Emails handed to the provider, bounces and complaints of the current UTC day.",
	}, []string{"kind"})
	warnings = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "newsgeister_admin_warnings", Help: "Warnings on the /admin overview now.",
	})
	backupAge = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "newsgeister_last_success_timestamp_seconds", Help: "When the newest successful backup and restore test started (Unix time; 0 for never).",
	}, []string{"task"})
)

func init() {
	metrics.Registry.MustRegister(queueWaiting, queueRunning, queueOldest, queueOldestLimit, jobsFailed, sourcesFetched,
		sourcesFailing, modelSpend, digests, mailToday, warnings, backupAge)
}

func readDatabase(ctx context.Context) error {
	m := services.From(ctx).Metrics
	if m.Addr == "" || !m.Database {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	return ReadDatabase(ctx)
}

// ReadDatabase sets the database's numbers in the metrics.
func ReadDatabase(ctx context.Context) error {
	now := date.Now(ctx).UTC()
	state, err := admin.Load(ctx, now)
	if err != nil {
		return err
	}
	var failed int64
	for _, q := range state.Queues {
		queueWaiting.WithLabelValues(q.Queue).Set(float64(q.Waiting))
		queueRunning.WithLabelValues(q.Queue).Set(float64(q.Running))
		queueOldest.WithLabelValues(q.Queue).Set(float64(q.OldestWaitSeconds))
		queueOldestLimit.WithLabelValues(q.Queue).Set(float64(q.MaxWaitSeconds))
		failed += q.Failed24h
	}
	jobsFailed.Set(float64(failed))
	sourcesFailing.Set(float64(state.Counts.FailingSources))
	warnings.Set(float64(len(state.Warnings())))
	setTime := func(task string, t *time.Time) {
		v := 0.0
		if t != nil {
			v = float64(t.Unix())
		}
		backupAge.WithLabelValues(task).Set(v)
	}
	setTime("backup", state.Backups.GoodBackup)
	setTime("restore_test", state.Backups.GoodRestore)

	type fetched struct {
		OK     int64 `db:"ok"`
		Failed int64 `db:"failed"`
	}
	f, err := db.SelectOne[fetched](ctx, `
		select count(*) filter (where consecutive_failures = 0) as ok, count(*) filter (where consecutive_failures > 0) as failed
		from sources where last_fetched_at >= $1`, now.Add(-time.Hour))
	if err != nil {
		return err
	}
	sourcesFetched.WithLabelValues("ok").Set(float64(f.OK))
	sourcesFetched.WithLabelValues("failed").Set(float64(f.Failed))

	st := services.From(ctx).Store
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	spent, err := st.AISpentSince(ctx, day)
	if err != nil {
		return err
	}
	modelSpend.Set(spent)

	type sends struct {
		Sent   int64 `db:"sent"`
		Failed int64 `db:"failed"`
	}
	d, err := db.SelectOne[sends](ctx, `
		select count(*) filter (where status = 'sent' and sent_at >= $1) as sent,
			count(*) filter (where status = 'failed' and updated_at >= $1) as failed
		from digest_sends where created_at >= $2`, now.Add(-24*time.Hour), now.Add(-72*time.Hour))
	if err != nil {
		return err
	}
	digests.WithLabelValues("sent").Set(float64(d.Sent))
	digests.WithLabelValues("failed").Set(float64(d.Failed))

	mail, err := st.MailCountsSince(ctx, day)
	if err != nil {
		return err
	}
	mailToday.WithLabelValues("sent").Set(float64(mail.Sent))
	mailToday.WithLabelValues("bounced").Set(float64(mail.Bounced))
	mailToday.WithLabelValues("complained").Set(float64(mail.Complained))

	return nil
}

// Requests counts each request and its time by route group (Group), for
// newsgeister_http_requests_total and _duration_seconds.
type Requests struct{}

func (Requests) Handle(r *web.Request, next web.Next) *web.Response {
	start := time.Now()
	res := next(r)
	group := Group(r.URL.Path)
	status := http.StatusOK
	if res != nil && res.Status != 0 {
		status = res.Status
	}
	metrics.HTTPRequests.WithLabelValues(group, method(r.Method), strconv.Itoa(status/100)+"xx").Inc()
	metrics.HTTPDuration.WithLabelValues(group).Observe(time.Since(start).Seconds())

	return res
}

// method is the request's method as a label: one of the few the app
// answers, or "other", so made-up methods add no series.
func method(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return m
	}

	return "other"
}

// groups maps a path's first segment to its route group. Every group is a
// fixed name: a path's IDs and handles never become a label.
var groups = map[string]string{
	"":                "guest",
	"login":           "guest",
	"register":        "guest",
	"forgot-password": "guest",
	"reset-password":  "guest",
	"impressum":       "guest",
	"privacy":         "guest",
	"terms":           "guest",
	"contact":         "guest",
	"locale":          "guest",
	"invites":         "guest",
	"opt-out":         "guest",
	"reports":         "guest",
	"auth":            "guest",
	"signup":          "guest",
	"up":              "health",
	"ready":           "health",
	"stream":          "stream",
	"saved":           "stream",
	"events":          "stream",
	"items":           "item",
	"friends":         "friends",
	"friend-requests": "friends",
	"recommendations": "friends",
	"comments":        "friends",
	"blocks":          "friends",
	"handles":         "friends",
	"agent":           "agent",
	"rules":           "rules",
	"sources":         "sources",
	"subscriptions":   "sources",
	"settings":        "settings",
	"email":           "settings",
	"exports":         "settings",
	"billing":         "settings",
	"stats":           "stats",
	"admin":           "admin",
	"webhooks":        "webhooks",
	"digest":          "digest",
	"d":               "digest",
	"build":           "assets",
	"fonts":           "assets",
	"favicon.ico":     "assets",
}

// Group is the route group of a path for the metrics: guest pages, the
// stream, an item, votes, friends, search, settings, the agent, admin,
// webhooks, assets, public recommendation pages, or other.
func Group(path string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	first := segments[0]
	switch {
	case first == "items" && len(segments) >= 3 && segments[2] == "vote":
		return "vote"
	case first == "friends" && len(segments) >= 2 && segments[1] == "search":
		return "search"
	case first == "billing" && len(segments) >= 2 && segments[1] == "webhook":
		return "webhooks"
	case strings.HasPrefix(first, "@"):
		// A person's public recommendations.
		return "public"
	}
	if g, ok := groups[first]; ok {
		return g
	}

	return "other"
}
