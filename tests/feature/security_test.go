package feature_test

import (
	"maps"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func productionClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	env := map[string]string{"APP_ENV": "production", "APP_URL": "https://example.com", "QUEUE_CONNECTION": "database",
		"EMAIL_HMAC_KEY": "base64:b3duLWtleS1mb3ItZW1haWwtaG1hY3MuLi4uLi4uLi4uLi4="}
	maps.Copy(env, legalEnv)

	return tests.New(t, laraveltest.Env(env))
}

// §8: every page carries a policy that only runs scripts with the
// request's nonce, and the script tags carry it.
func TestEveryPageCarriesTheSecurityHeaders(t *testing.T) {
	client := productionClient(t)
	for _, path := range []string{"/", "/login", "/privacy", "/no-such-page"} {
		res := client.WithHeader("X-Forwarded-Proto", "https").Get(path)
		csp := res.Header.Get("Content-Security-Policy")
		nonce := regexp.MustCompile(`script-src 'nonce-([^']+)' 'strict-dynamic'`).FindStringSubmatch(csp)
		if nonce == nil {
			t.Fatalf("%s: Content-Security-Policy %q has no script nonce", path, csp)
		}
		if strings.Contains(csp, "unsafe-inline' 'nonce") || strings.Contains(strings.SplitN(strings.SplitN(csp, "script-src", 2)[1], ";", 2)[0], "unsafe") {
			t.Errorf("%s: scripts may run inline: %s", path, csp)
		}
		for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'none'", "font-src 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: Content-Security-Policy lacks %q: %s", path, want, csp)
			}
		}
		if strings.Contains(csp, "localhost") {
			t.Errorf("%s: production allows the dev server: %s", path, csp)
		}
		res.AssertHeader("Strict-Transport-Security", "max-age=31536000").
			AssertHeader("X-Content-Type-Options", "nosniff").
			AssertHeader("Referrer-Policy", "strict-origin-when-cross-origin").
			AssertHeader("X-Frame-Options", "DENY").
			AssertHeaderContains("Permissions-Policy", "camera=()").
			AssertHeaderContains("Permissions-Policy", "geolocation=()")
		tags := regexp.MustCompile(`<script[^>]*>`).FindAllString(res.Body, -1)
		if len(tags) == 0 {
			t.Errorf("%s: no script tags", path)
		}
		for _, tag := range tags {
			if strings.Contains(tag, `type="application/json"`) {
				continue
			}
			if !strings.Contains(tag, `nonce="`+nonce[1]+`"`) {
				t.Errorf("%s: a script without the nonce: %s", path, tag)
			}
		}
		if strings.Contains(res.Body, "fonts.googleapis.com") || strings.Contains(res.Body, "fonts.gstatic.com") {
			t.Errorf("%s loads a font from Google", path)
		}
	}
	// A new nonce for every request.
	a := client.Get("/").Header.Get("Content-Security-Policy")
	b := client.Get("/").Header.Get("Content-Security-Policy")
	if a == b {
		t.Error("two requests share a nonce")
	}
}

func TestHSTSOnlyInProduction(t *testing.T) {
	tests.New(t).Get("/").AssertHeaderMissing("Strict-Transport-Security").
		AssertHeaderPresent("Content-Security-Policy").AssertHeader("X-Content-Type-Options", "nosniff")
}

func TestTheDevServerIsAllowedOnlyLocally(t *testing.T) {
	local := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))
	csp := local.Get("/").Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "ws://localhost:*") {
		t.Errorf("the local policy doesn't allow the Vite dev server: %s", csp)
	}
	if !strings.Contains(csp, "'nonce-") {
		t.Errorf("the local policy has no nonce: %s", csp)
	}
}

// §8: the session cookie is Secure, HttpOnly and SameSite=Lax in
// production, whatever SESSION_SECURE_COOKIE says.
func TestTheSessionCookieIsSecureInProduction(t *testing.T) {
	env := map[string]string{"APP_ENV": "production", "APP_URL": "https://example.com", "QUEUE_CONNECTION": "database",
		"EMAIL_HMAC_KEY": "base64:b3duLWtleS1mb3ItZW1haWwtaG1hY3MuLi4uLi4uLi4uLi4=", "SESSION_SECURE_COOKIE": "false",
		"SESSION_SAME_SITE": "none", "SESSION_HTTP_ONLY": "false"}
	maps.Copy(env, legalEnv)
	client := tests.New(t, laraveltest.Env(env))
	res := client.Get("/login").AssertOK()
	var session *http.Cookie
	for _, line := range res.Header.Values("Set-Cookie") {
		c, err := http.ParseSetCookie(line)
		if err == nil && strings.HasSuffix(c.Name, "_session") {
			session = c
		}
	}
	if session == nil {
		t.Fatal("no session cookie")
	}
	if !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie Secure=%v HttpOnly=%v SameSite=%v", session.Secure, session.HttpOnly, session.SameSite)
	}
}
