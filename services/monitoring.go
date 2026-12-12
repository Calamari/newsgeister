package services

import (
	"net/url"

	"github.com/getsentry/sentry-go"
	"go.laravel.com/config"
)

// Metrics holds the metrics endpoint's settings (docs/how-to/monitoring.md).
type Metrics struct {
	// Addr is where each long-running process serves /metrics
	// (METRICS_ADDR, such as 0.0.0.0:9090); empty serves nothing.
	Addr string
	// Token, when set, is the bearer token a scrape must send
	// (METRICS_TOKEN).
	Token string
	// Database lets the web process read the queues and the day's numbers
	// into the metrics (METRICS_DATABASE, default true).
	Database bool
}

func newMetrics(env *config.Env) Metrics {
	return Metrics{
		Addr:     env.String("METRICS_ADDR", ""),
		Token:    env.String("METRICS_TOKEN", ""),
		Database: env.Bool("METRICS_DATABASE", true),
	}
}

// Tracking holds the browser's error tracking (docs/how-to/monitoring.md).
// The server's is set up with the logger (monitoring.Tracking).
type Tracking struct {
	// BrowserDSN is where the browser sends its errors
	// (SENTRY_BROWSER_DSN); empty sends nothing and loads no SDK. A
	// browser DSN is public by design: it can only send events.
	BrowserDSN string `json:"dsn"`
	// BrowserOrigin is the DSN's origin, which the Content Security Policy
	// lets the browser connect to.
	BrowserOrigin string `json:"-"`
	Environment   string `json:"environment"`
	Release       string `json:"release"`
}

func newTracking(env *config.Env, app config.App) Tracking {
	t := Tracking{Environment: string(app.Env), Release: env.String("APP_VERSION", "")}
	dsn := env.String("SENTRY_BROWSER_DSN", "")
	if dsn == "" {
		return t
	}
	if _, err := sentry.NewDsn(dsn); err != nil {
		return t
	}
	if u, err := url.Parse(dsn); err == nil {
		t.BrowserDSN = dsn
		t.BrowserOrigin = u.Scheme + "://" + u.Host
	}

	return t
}
