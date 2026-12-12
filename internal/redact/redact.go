// Package redact takes what mustn't leave the app out of a text that
// will: a provider's or a job's error, on its way to the logs, a table or
// an admin page. It replaces email addresses, the query strings of URLs
// (signatures, tokens, addresses) and anything shaped like an API key or
// a bearer token.
package redact

import "regexp"

var (
	// query is a URL's query string, up to its fragment or the end of the
	// URL as an error prints it.
	query = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.\-]*://[^\s"'<>?#]*)\?[^\s"'<>#]*`)
	// quoted is an address with a quoted local part, "mara x"@example.com.
	quoted = regexp.MustCompile(`"[^"\r\n]{0,64}"(?:@|%40)[\p{L}\p{N}.\-\[\]:]+`)
	// address is anything shaped like an email address: a local part, an
	// @ (or %40, from a URL) and a domain, in any case, with Unicode (IDN)
	// or punycode (xn--) domains, inside the quotes or brackets providers
	// print around them. The local part takes what RFC 5322 allows
	// unquoted, the apostrophe of o'brien@ included, except = / and ?,
	// which in an error more often end a key or a path ("to=ana@…").
	address = regexp.MustCompile("[\\p{L}\\p{N}._%+\\-'!#$&*^`{|}~]+(?:@|%40)[\\p{L}\\p{N}.\\-\\[\\]:]+")
	// secret is an API key or token of the shapes the app holds:
	// Anthropic (sk-ant-…), other sk- keys, Voyage (pa-…), Mollie
	// (live_…, test_…, access_…), eusend (eu_live_…, eu_test_…), Resend
	// (re_…), webhook signing secrets (whsec_…), age secret keys, and any
	// bearer token.
	secret = regexp.MustCompile(`\b(?:AGE-SECRET-KEY-(?:PQ-)?1[A-Z0-9]+|whsec_[A-Za-z0-9+/=]+|re_[A-Za-z0-9_]{16,}|sk-ant-[A-Za-z0-9_\-]+|sk-[A-Za-z0-9_\-]{20,}|pa-[A-Za-z0-9_\-]{20,}|eu_(?:live|test)_[A-Za-z0-9_\-]+|(?:live|test|access)_[A-Za-z0-9]{20,})`)
	bearer = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=\-]+`)
)

// Text redacts s: addresses become "[address]", query strings "?…",
// keys and tokens "[secret]".
func Text(s string) string {
	s = query.ReplaceAllString(s, "$1?…")
	s = bearer.ReplaceAllString(s, "$1 [secret]")
	s = secret.ReplaceAllString(s, "[secret]")
	s = quoted.ReplaceAllString(s, "[address]")

	return address.ReplaceAllString(s, "[address]")
}
