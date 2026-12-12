// Package redact takes what mustn't leave the app out of a text that
// will: a provider's or a job's error, on its way to the logs, a table or
// an admin page. It replaces email addresses, the query strings of URLs
// (signatures, tokens, addresses), the tokens in the paths of the app's
// own links (a password reset, an invite, an opt-out) and anything shaped
// like an API key or a bearer token.
package redact

import (
	"regexp"
	"strings"
)

// TokenRoutes are the app's routes with a secret in the path: whoever has
// the path can use it. Text and Path put the route's pattern in its place.
// tests/feature checks that every route with a {token}, {code} or {hash}
// is here. A secret in a signed URL's query string goes with the query.
var TokenRoutes = []string{
	"/reset-password/{token}",
	"/invites/{token}",
	"/opt-out/{code}",
	"/d/{token}",
	"/digest/unsubscribe/{code}",
	"/settings/email/{user}/{hash}",
	"/email/verify/{id}/{hash}",
}

// segment is one path segment.
const segment = `[^/\s"'<>?#]+`

type tokenRoute struct {
	re      *regexp.Regexp
	pattern string
}

// tokenRoutes match a token route's path where a path starts: at the start
// of the text, after a space, a quote, a bracket, = or a URL's host.
var tokenRoutes = func() []tokenRoute {
	routes := make([]tokenRoute, len(TokenRoutes))
	for i, pattern := range TokenRoutes {
		var b strings.Builder
		for _, part := range strings.Split(strings.TrimPrefix(pattern, "/"), "/") {
			b.WriteString("/")
			if strings.HasPrefix(part, "{") {
				b.WriteString(segment)
			} else {
				b.WriteString(regexp.QuoteMeta(part))
			}
		}
		routes[i] = tokenRoute{
			re:      regexp.MustCompile(`(^|[\s"'(\[<=,]|://[^/\s"'<>]+)` + b.String() + `([/?#\s"'<>)\],]|$)`),
			pattern: pattern,
		}
	}
	return routes
}()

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
// keys and tokens "[secret]", and the path of a token route its pattern
// (/reset-password/{token}).
func Text(s string) string {
	s = query.ReplaceAllString(s, "$1?…")
	s = tokenPaths(s)
	s = bearer.ReplaceAllString(s, "$1 [secret]")
	s = secret.ReplaceAllString(s, "[secret]")
	s = quoted.ReplaceAllString(s, "[address]")

	return address.ReplaceAllString(s, "[address]")
}

func tokenPaths(s string) string {
	for _, r := range tokenRoutes {
		s = r.re.ReplaceAllString(s, "${1}"+r.pattern+"${2}")
	}

	return s
}

// id is a path segment that names a record: a number, or 16 or more
// letters, digits, - and _ with at least one digit (a UUID, a token or a
// hash of a route this package doesn't know).
var id = regexp.MustCompile(`^(?:[0-9]+|[A-Za-z0-9_\-]*[0-9][A-Za-z0-9_\-]*)$`)

// Path is a request path as its route's pattern, for an error report: a
// token route's pattern, and {id} for every segment that names a record
// (/items/{id}/open). Nothing secret or personal is left in it.
func Path(path string) string {
	path = tokenPaths(path)
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") || part == "" {
			continue
		}
		if strings.HasPrefix(part, "@") {
			parts[i] = "{handle}"
			continue
		}
		if id.MatchString(part) && (len(part) >= 16 || strings.Trim(part, "0123456789") == "") {
			parts[i] = "{id}"
		}
	}

	return Text(strings.Join(parts, "/"))
}
