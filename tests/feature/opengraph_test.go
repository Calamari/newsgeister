package feature_test

import (
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"
)

// The test client asks for pages at http://example.com; addresses in the
// head are built from the host asked for.
//
// Every page someone sees signed out carries the tags link previews read,
// in the request's language, with the page's own title where it has one.
func TestSignedOutPagesHaveLinkPreviews(t *testing.T) {
	client := tests.New(t)

	for path, title := range map[string]string{
		"/":                "NewsGeister",
		"/login":           "Sign in · NewsGeister",
		"/register":        "Sign up · NewsGeister",
		"/forgot-password": "Reset your password · NewsGeister",
		"/contact":         "Contact · NewsGeister",
		"/privacy":         "Privacy policy · NewsGeister",
		"/reports/new":     "Report content · NewsGeister",
	} {
		client.Get(path).AssertOK().
			AssertMeta("og:type", "website").
			AssertMeta("og:site_name", "NewsGeister").
			AssertMeta("og:title", title).
			AssertMeta("og:url", "http://example.com"+path).
			AssertMeta("og:locale", "en_US").
			AssertMeta("og:description", "The news you follow, without the noise: your own sources in one calm stream.").
			AssertMeta("og:image", "http://example.com/social.png").
			AssertMeta("og:image:width", "1200").
			AssertMeta("twitter:card", "summary_large_image").
			AssertMeta("twitter:title", title)
	}

	// An address with a token isn't repeated; the page still previews.
	client.Get("/reset-password/some-token").AssertOK().
		AssertMeta("og:title", "NewsGeister").
		AssertMetaMissing("og:url")

	client.Get("/social.png").AssertOK().AssertHeader("Content-Type", "image/png")

	client.WithHeader("Accept-Language", "de-DE,de;q=0.9").Get("/login").AssertOK().
		AssertMeta("og:title", "Anmelden · NewsGeister").
		AssertMeta("og:locale", "de_DE").
		AssertMeta("og:description", "Die Nachrichten, denen du folgst, ohne das Rauschen: deine eigenen Quellen in einem ruhigen Stream.")
}

// Pages a signed-in person sees, the legal pages included, get no preview
// tags: they are private, and a shared link opens the sign-in page.
func TestSignedInPagesHaveNoLinkPreviews(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) {})

	client.ActingAs(&user).Get("/privacy").AssertOK().
		AssertMetaMissing("og:title").
		AssertMetaMissing("og:image").
		AssertMetaMissing("twitter:card")
}

func TestLLMsTxtDescribesTheApp(t *testing.T) {
	client := tests.New(t)

	res := client.Get("/llms.txt").AssertOK().
		AssertHeader("Content-Type", "text/markdown; charset=utf-8")
	for _, want := range []string{
		"# NewsGeister\n",
		"\n> NewsGeister is a news reader",
		"[Sign up](" + page(client, "/register") + ")",
		"[Privacy policy](" + page(client, "/privacy") + ")",
	} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("llms.txt lacks %q:\n%s", want, res.Body)
		}
	}
}
