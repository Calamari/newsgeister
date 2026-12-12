// Package readiness is /ready: 200 when the database answers and every
// migration has run, 503 otherwise. Unlike /up (the process is alive) it
// tells a deploy when the new version may take traffic. The body never
// says why; the log does.
package readiness

import (
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/health"
)

func Show(r *web.Request) *web.Response {
	if err := health.Ready(r); err != nil {
		slog.WarnContext(r, "Not ready.", "error", err)
		return web.Text("Not ready.").WithStatus(http.StatusServiceUnavailable).WithHeader("Cache-Control", "no-store")
	}

	return web.Text("Ready.").WithHeader("Cache-Control", "no-store")
}
