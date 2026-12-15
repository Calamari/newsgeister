// Package security sets the headers every response carries: a Content
// Security Policy whose scripts need the request's nonce (the vite tags
// carry it), HSTS in production, and the headers that keep the browser
// from sniffing types, sending full referrers, framing the app or opening
// device features. Nothing the browser loads may come from another host:
// fonts are self-hosted and no picture is loaded from a publisher.
package security

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/vite"
	"go.laravel.com/web"
)

// Headers is the global middleware that sets the security headers.
type Headers struct {
	// Production adds Strict-Transport-Security; Local lets the Vite dev
	// server on this machine serve scripts, styles and its HMR socket.
	Production bool
	Local      bool
	// ReportTo, when set, is the origin the browser may also send its
	// errors to (SENTRY_BROWSER_DSN, docs/how-to/monitoring.md).
	ReportTo func(context.Context) string
}

// For returns the middleware for the app's environment.
func For(cfg *config.Config) Headers {
	return Headers{Production: cfg.App.Env == config.Production, Local: cfg.App.Env == config.Local}
}

// devServer is where the Vite dev server may run locally (any port).
const devServer = "http://localhost:* ws://localhost:* http://127.0.0.1:* ws://127.0.0.1:*"

// Policy is the Content Security Policy for a response with nonce.
func (h Headers) Policy(nonce string) string {
	return h.policy(nonce, "")
}

func (h Headers) policy(nonce, reportTo string) string {
	extra := ""
	if h.Local {
		extra = " " + devServer
	}
	connect := "'self'" + extra
	if reportTo != "" {
		connect += " " + reportTo
	}
	directives := []string{
		"default-src 'self'",
		// Only scripts with the nonce, and what they import.
		"script-src 'nonce-" + nonce + "' 'strict-dynamic'" + extra,
		// React and Inertia's progress bar set inline styles; styles can't
		// run code.
		"style-src 'self' 'unsafe-inline'" + extra,
		"img-src 'self' data: blob:" + extra,
		"font-src 'self' data:" + extra,
		"connect-src " + connect,
		"frame-src 'none'",
		"frame-ancestors 'none'",
		"form-action 'self'",
		"base-uri 'none'",
		"object-src 'none'",
		"manifest-src 'self'",
		// The service worker at /sw.js (ADR 0014).
		"worker-src 'self'",
	}

	return strings.Join(directives, "; ")
}

// PermissionsPolicy turns off the device features the app never uses.
const PermissionsPolicy = "accelerometer=(), autoplay=(), browsing-topics=(), camera=(), display-capture=(), " +
	"geolocation=(), gyroscope=(), magnetometer=(), microphone=(), midi=(), payment=(), usb=()"

func (h Headers) Handle(r *web.Request, next web.Next) *web.Response {
	nonce := rand.Text()
	res := next(r.WithContext(vite.WithCSPNonce(r.Context(), nonce)))
	if res == nil {
		return res
	}
	// A stricter policy set by the handler (stored files are served
	// sandboxed) stays.
	if res.Header.Get("Content-Security-Policy") == "" {
		reportTo := ""
		if h.ReportTo != nil {
			reportTo = h.ReportTo(r.Context())
		}
		res = res.WithHeader("Content-Security-Policy", h.policy(nonce, reportTo))
	}
	res = res.WithHeader("X-Content-Type-Options", "nosniff").
		WithHeader("Referrer-Policy", "strict-origin-when-cross-origin").
		WithHeader("Permissions-Policy", PermissionsPolicy).
		WithHeader("X-Frame-Options", "DENY").
		WithHeader("Cross-Origin-Opener-Policy", "same-origin")
	if h.Production {
		res = res.WithHeader("Strict-Transport-Security", "max-age=31536000")
	}

	return res
}

// Configure makes the session cookie Secure, HttpOnly and SameSite=Lax (or
// Strict, if asked for) in production, whatever the environment says: the
// app runs behind TLS there, and the cookie must never travel in clear or
// be readable by scripts.
func Configure(cfg *config.Config) {
	if cfg.App.Env != config.Production {
		return
	}
	cfg.Session.Secure = config.SecureAlways
	cfg.Session.HTTPOnly = true
	if cfg.Session.SameSite != http.SameSiteStrictMode {
		cfg.Session.SameSite = http.SameSiteLaxMode
	}
}
