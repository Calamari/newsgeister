package redact_test

import (
	"testing"

	"app/internal/redact"
)

func TestTextRedactsAddressesQueriesAndSecrets(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"550 mailbox ana@example.com unavailable", "550 mailbox [address] unavailable"},
		{"550 <Ana.Berg@Example.COM>: no such user", "550 <[address]>: no such user"},
		{`invalid "to": ana+digest@münchen.de`, `invalid "to": [address]`},
		{"to=ana@xn--mnchen-3ya.de, cc=bob@example.org", "to=[address], cc=[address]"},
		{"jörg@bücher.example rejected", "[address] rejected"},
		{"421 try again later", "421 try again later"},
		{`smtp: RCPT TO: 550 <o'brien@example.com> unknown`, `smtp: RCPT TO: 550 <[address]> unknown`},
		{`smtp: RCPT TO: 550 <"mara x"@example.com> unknown`, `smtp: RCPT TO: 550 <[address]> unknown`},
		{"to mara%40example.com failed", "to [address] failed"},
		{
			`Get "https://newsgeister.test/opt-out/abc?expires=1&signature=deadbeefcafebabe&email=mara%40example.com": context deadline exceeded`,
			`Get "https://newsgeister.test/opt-out/{code}?…": context deadline exceeded`,
		},
		{"GET https://example.com/feed.xml?token=abc#top: 404", "GET https://example.com/feed.xml?…#top: 404"},
		{`anthropic: 401 invalid x-api-key sk-ant-api03-AbCdEf0123456789`, `anthropic: 401 invalid x-api-key [secret]`},
		{
			`mollie: POST https://api.mollie.com/v2/payments failed with key live_abcdefghijklmnopqrstuvwxyz1234`,
			`mollie: POST https://api.mollie.com/v2/payments failed with key [secret]`,
		},
		{"key=test_dHar4XY7LxsDOtmnkVtjNVWXLSlXsM rejected", "key=[secret] rejected"},
		{"eusend: key eu_live_x1y2z3 and eu_test_abc", "eusend: key [secret] and [secret]"},
		{"Authorization: Bearer abc.def-ghi_123", "Authorization: Bearer [secret]"},
		{`relation "test_pushes" does not exist`, `relation "test_pushes" does not exist`},
		{"queue: person.with.a.very.long.local.part@exam", "queue: [address]"},
	} {
		if got := redact.Text(tc.in); got != tc.want {
			t.Errorf("Text(%q)\n = %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestTextPutsTheRoutePatternForATokenInThePath(t *testing.T) {
	const token = "f3a9c2e17b5d4e0c9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f"
	for _, tc := range []struct{ in, want string }{
		{"/reset-password/" + token, "/reset-password/{token}"},
		{`path=/reset-password/` + token + ` status=500`, `path=/reset-password/{token} status=500`},
		{`{"path":"/invites/` + token + `/acceptance"}`, `{"path":"/invites/{token}/acceptance"}`},
		{"GET https://news.example.org/d/" + token + "?u=1 failed", "GET https://news.example.org/d/{token}?… failed"},
		{"/opt-out/" + token, "/opt-out/{code}"},
		{"/digest/unsubscribe/" + token, "/digest/unsubscribe/{code}"},
		{"/settings/email/12/" + token, "/settings/email/{user}/{hash}"},
		{"/email/verify/12/" + token, "/email/verify/{id}/{hash}"},
		// Not a path of ours.
		{"open /usr/share/d/file: no such file", "open /usr/share/d/file: no such file"},
		{"/invites", "/invites"},
	} {
		if got := redact.Text(tc.in); got != tc.want {
			t.Errorf("Text(%q)\n = %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestPathIsTheRoutePattern(t *testing.T) {
	for in, want := range map[string]string{
		"/reset-password/f3a9c2e17b5d4e0c9a8b7c6d5e4f3a2b": "/reset-password/{token}",
		"/items/12345/open": "/items/{id}/open",
		"/admin/jobs/failed/01a26871-5a41-72f0-b816-24c196cfe0ad/retries": "/admin/jobs/failed/{id}/retries",
		"/@ana/recommendations": "/{handle}/recommendations",
		"/settings":             "/settings",
		"/build/assets/app.js":  "/build/assets/app.js",
		"/subscriptions/7":      "/subscriptions/{id}",
	} {
		if got := redact.Path(in); got != want {
			t.Errorf("Path(%q) = %q, want %q", in, got, want)
		}
	}
}
