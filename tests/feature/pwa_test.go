package feature_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"app/resources"
	"app/tests"
)

// The manifest has what browsers need to offer the install: a name, a start
// URL, standalone display and 192 and 512 pixel icons that exist, one of
// them maskable.
func TestTheManifestMakesTheAppInstallable(t *testing.T) {
	client := tests.New(t)
	res := client.Get("/manifest.webmanifest").AssertOK().
		AssertHeader("Content-Type", "application/manifest+json").
		AssertJSONPath("name", "NewsGeister").
		AssertJSONPath("id", "/").
		AssertJSONPath("start_url", "/stream").
		AssertJSONPath("scope", "/").
		AssertJSONPath("display", "standalone").
		AssertJSONPath("lang", "en")

	var manifest struct {
		Icons []struct{ Src, Sizes, Purpose string }
	}
	if err := json.Unmarshal([]byte(res.Body), &manifest); err != nil {
		t.Fatal(err)
	}
	sizes := map[string]bool{}
	maskable := false
	for _, icon := range manifest.Icons {
		if _, err := os.Stat("../../public" + icon.Src); err != nil {
			t.Errorf("icon %s: %v", icon.Src, err)
		}
		sizes[icon.Sizes] = true
		maskable = maskable || icon.Purpose == "maskable"
	}
	if !sizes["192x192"] || !sizes["512x512"] || !maskable {
		t.Errorf("icons lack 192, 512 or a maskable one: %+v", manifest.Icons)
	}

	// The app opens on the stream, or on the login page for someone signed
	// out, who then comes back to the stream.
	client.WithoutRedirects().Get("/stream").AssertRedirect("/login")

	client.WithHeader("Accept-Language", "de-DE,de;q=0.9").Get("/manifest.webmanifest").
		AssertJSONPath("lang", "de").AssertJSONPath("shortcuts.1.name", "Gemerkt")
}

// The theme colour is the design system's ground, and every page names the
// manifest, the colour and the touch icon.
func TestThePagesCarryTheAppMetadata(t *testing.T) {
	var tokens struct {
		Color struct {
			Tokens []struct{ Name, Value string }
		}
	}
	data, err := os.ReadFile("../../resources/design-system/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &tokens); err != nil {
		t.Fatal(err)
	}
	for _, token := range tokens.Color.Tokens {
		if token.Name == "ground" && !strings.EqualFold(token.Value, resources.ThemeColor) {
			t.Errorf("ThemeColor %s is not ground %s", resources.ThemeColor, token.Value)
		}
	}

	body := tests.New(t).Get("/").AssertOK().Body
	for _, want := range []string{
		`<link rel="manifest" href="/manifest.webmanifest">`,
		`<meta name="theme-color" content="` + resources.ThemeColor + `">`,
		`<link rel="apple-touch-icon" href="/icons/apple-touch-icon.png">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

// The worker is served from the root, never from a stale copy, with its
// version filled in, and the policy lets it run.
func TestTheServiceWorkerIsServedFromTheRoot(t *testing.T) {
	res := tests.New(t).Get("/sw.js").AssertOK().
		AssertHeader("Content-Type", "text/javascript; charset=utf-8").
		AssertHeader("Cache-Control", "no-cache").
		AssertHeaderContains("Content-Security-Policy", "worker-src 'self'")
	// Browsers ask for the worker and the manifest on their own: no
	// session is started (or stored) for them.
	res.AssertHeaderMissing("Set-Cookie")
	tests.New(t).Get("/manifest.webmanifest").AssertOK().AssertHeaderMissing("Set-Cookie")
	if strings.Contains(res.Body, "__VERSION__") || !strings.Contains(res.Body, "const VERSION = '") {
		t.Errorf("the worker's version is not filled in: %.200s", res.Body)
	}
}

// The worker keeps the Offline page; it asks without cookies, so the page
// is the guests' one, in the language it asks for.
func TestTheOfflinePageRendersInEitherLanguage(t *testing.T) {
	client := tests.New(t)
	res := client.Get("/offline").AssertOK().AssertInertia("Offline").AssertProp("auth.user", nil).AssertProp("locale", "en")
	// The worker sets the page's address in this tag (atAddress in sw.js).
	if !strings.Contains(res.Body, `<script data-page="app" type="application/json">`) {
		t.Error("the Offline page's JSON is not in the tag the worker rewrites")
	}
	client.WithHeader("Accept-Language", "de").Get("/offline").AssertOK().AssertInertia("Offline").AssertProp("locale", "de")
}
