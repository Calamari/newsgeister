// Package readiness is /up and /ready. /up says the process answers,
// without touching the database: a plain "OK". /ready is 200 when the
// database answers and every migration has run, 503 otherwise; unlike /up
// it tells a deploy when the new version may take traffic. Its answer is
// kept for CacheFor, so a flood of calls costs the database one query
// every two seconds. The body never says why; the log does.
package readiness

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/health"
)

// CacheFor is how long /ready keeps its answer.
const CacheFor = 2 * time.Second

func Up(r *web.Request) *web.Response {
	return web.Text("OK").WithHeader("Cache-Control", "no-store")
}

var last struct {
	sync.Mutex
	at  time.Time
	err error
}

func Show(r *web.Request) *web.Response {
	now := date.Now(r)
	last.Lock()
	if last.at.IsZero() || now.Sub(last.at) >= CacheFor || now.Before(last.at) {
		last.at, last.err = now, health.Ready(r)
		if last.err != nil {
			slog.WarnContext(r, "Not ready.", "error", last.err)
		}
	}
	err := last.err
	last.Unlock()
	if err != nil {
		return web.Text("Not ready.").WithStatus(http.StatusServiceUnavailable).WithHeader("Cache-Control", "no-store")
	}

	return web.Text("Ready.").WithHeader("Cache-Control", "no-store")
}
