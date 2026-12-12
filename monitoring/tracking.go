package monitoring

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"time"

	"github.com/getsentry/sentry-go"
	sentryslog "github.com/getsentry/sentry-go/slog"
	"go.laravel.com/config"
	"go.laravel.com/log"
	"go.laravel.com/web"

	"app/internal/redact"
)

// Tracking is the app's LogHandler: every log line is redacted (no
// address, token or query string reaches a log), and with SENTRY_DSN set
// the error lines also go to that Sentry-compatible service, with the
// request's path as its route pattern (/reset-password/{token}) and
// scrubbed again on the way out (Scrub). Without a DSN nothing is sent
// anywhere.
func Tracking(next slog.Handler, env *config.Env) (slog.Handler, error) {
	dsn := env.String("SENTRY_DSN", "")
	if dsn == "" {
		return redact.NewHandler(next), nil
	}
	transport := sentry.NewHTTPSyncTransport()
	transport.Timeout = 3 * time.Second
	err := sentry.Init(sentry.ClientOptions{
		Dsn:         dsn,
		Environment: env.String("APP_ENV", "production"),
		Release:     env.String("APP_VERSION", ""),
		Transport:   transport,
		// No IP address, no user, no request body, cookies or headers.
		SendDefaultPII: false,
		BeforeSend:     Scrub,
		// Breadcrumbs would carry log lines and URLs from before the error.
		MaxBreadcrumbs: -1,
	})
	if err != nil {
		return nil, fmt.Errorf("config: SENTRY_DSN: %w", err)
	}
	errors := sentryslog.Option{LogLevel: []slog.Level{slog.LevelError}}.NewSentryHandler(context.Background())

	return redact.NewHandler(slog.NewMultiHandler(next, routePaths{web.LogHandler(errors)})), nil
}

// routePaths puts a log line's "path" (the framework adds the request's)
// as its route pattern, for the error tracker.
type routePaths struct{ next slog.Handler }

func (h routePaths) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h routePaths) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "path" && a.Value.Kind() == slog.KindString {
			a = slog.String(a.Key, redact.Path(a.Value.String()))
		}
		out.AddAttrs(a)
		return true
	})

	return h.next.Handle(ctx, out)
}

func (h routePaths) WithAttrs(attrs []slog.Attr) slog.Handler {
	for i, a := range attrs {
		if a.Key == "path" && a.Value.Kind() == slog.KindString {
			attrs[i] = slog.String(a.Key, redact.Path(a.Value.String()))
		}
	}

	return routePaths{h.next.WithAttrs(attrs)}
}

func (h routePaths) WithGroup(name string) slog.Handler { return routePaths{h.next.WithGroup(name)} }

// Report opens an issue with a stack for each server error and each
// failed job, command or task, when SENTRY_DSN is set.
func Report(ctx context.Context, err error) {
	if !TrackingOn() {
		return
	}
	sentry.WithScope(func(scope *sentry.Scope) {
		if id := web.RequestID(ctx); id != "" {
			scope.SetTag("request_id", id)
		}
		for _, attr := range log.Attrs(ctx) {
			scope.SetTag(attr.Key, redact.Text(attr.Value.String()))
		}
		sentry.CaptureException(err)
	})
}

// TrackingOn reports whether errors go to a Sentry-compatible service.
func TrackingOn() bool {
	c := sentry.CurrentHub().Client()

	return c != nil && c.Options().Dsn != ""
}

// safeHeaders are the request headers an event may keep.
var safeHeaders = map[string]bool{"Accept": true, "Content-Type": true, "Content-Length": true}

// Scrub takes out of an event what must not leave the app: the user, the
// request's body, cookies, query string and headers (but the harmless
// ones), the request's path but its route pattern, and any address,
// token or key in the texts that stay.
func Scrub(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	if event == nil {
		return nil
	}
	event.User = sentry.User{}
	event.ServerName = ""
	event.Breadcrumbs = nil
	event.Message = redact.Text(event.Message)
	event.Transaction = redact.Text(event.Transaction)
	if r := event.Request; r != nil {
		r.Data, r.Cookies, r.QueryString, r.Env = "", "", "", nil
		if u, err := url.Parse(r.URL); err == nil {
			u.RawQuery, u.Fragment, u.User = "", "", nil
			u.Path, u.RawPath = redact.Path(u.Path), ""
			r.URL = redact.Text(u.String())
		} else {
			r.URL = ""
		}
		headers := map[string]string{}
		for name, value := range r.Headers {
			if safeHeaders[name] {
				headers[name] = value
			}
		}
		r.Headers = headers
	}
	for i := range event.Exception {
		event.Exception[i].Value = redact.Text(event.Exception[i].Value)
	}
	for k, v := range event.Tags {
		event.Tags[k] = redact.Text(v)
	}
	for name, c := range event.Contexts {
		clean := maps.Clone(c)
		for k, v := range clean {
			clean[k] = scrubValue(v)
		}
		event.Contexts[name] = clean
	}
	for i := range event.Logs {
		event.Logs[i].Body = redact.Text(event.Logs[i].Body)
	}

	return event
}

func scrubValue(v any) any {
	switch v := v.(type) {
	case string:
		return redact.Text(v)
	case error:
		return redact.Text(v.Error())
	case map[string]any:
		clean := make(map[string]any, len(v))
		for k, e := range v {
			clean[k] = scrubValue(e)
		}
		return clean
	case []any:
		clean := make([]any, len(v))
		for i, e := range v {
			clean[i] = scrubValue(e)
		}
		return clean
	case fmt.Stringer:
		return redact.Text(v.String())
	}

	return v
}
