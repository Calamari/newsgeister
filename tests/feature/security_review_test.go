package feature_test

import (
	"net/url"
	"testing"

	"app/tests"
)

// A form sent with a stale CSRF token gets the Error page (419, "Page
// expired") in the page's language, not the framework's plain page.
func TestAnExpiredFormShowsTheErrorPage(t *testing.T) {
	client := tests.New(t)
	client.WithHeader("Sec-Fetch-Site", "cross-site").WithHeader("Accept-Language", "de").
		Post("/locale", url.Values{"locale": {"en"}}).
		AssertStatus(419).AssertInertia("Error").AssertProp("error.status", 419).AssertProp("locale", "de").
		AssertHeader("X-Csrf-Error", "token-mismatch")
}
