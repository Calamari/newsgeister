package ingest

import (
	"net/url"
	"slices"
	"strings"
)

// trackingParams are query parameters that only identify a campaign or a
// click, never the article.
var trackingParams = []string{
	"fbclid", "gclid", "dclid", "gbraid", "wbraid", "msclkid", "yclid", "igshid",
	"mc_cid", "mc_eid", "_ga", "_gl", "xtor", "ito", "cmpid", "s_cid", "smid", "emc",
	"ocid", "ftag", "spm", "guccounter", "guce_referrer", "guce_referrer_sig",
	// Gift links: a newsletter that shares a paywalled story adds a token
	// per issue (Bloomberg, The New York Times, The Washington Post), so
	// the same story would get a new address every time.
	"accesstoken", "unlocked_article_code", "pwapi_token",
}

// trackingPrefixes cover families such as utm_source, wt_mc (Webtrekk),
// at_medium (AT Internet), ns_campaign (comScore), pk_ (Piwik), mtm_ (Matomo).
var trackingPrefixes = []string{"utm_", "wt_", "at_", "ns_", "pk_", "mtm_"}

// Canonicalize normalises an article URL so that the same article reached
// through different links compares equal: lowercase scheme and host, no
// default port, no fragment, no tracking parameters, sorted query.
// It returns "" for anything that isn't an absolute http(s) URL.
func Canonicalize(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}

	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}

	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	u.Host = host
	if port != "" {
		u.Host = host + ":" + port
	}

	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path == "" {
		u.Path = "/"
	}

	u.RawQuery = cleanQuery(u.RawQuery)

	return u.String()
}

// cleanQuery drops tracking parameters and sorts the rest. A query that
// net/url can't parse (such as one with a semicolon, which it rejects) keeps
// its text and order; only tracking parameters are cut from it, so that two
// articles that differ in such a query don't end up with the same URL.
func cleanQuery(raw string) string {
	query, err := url.ParseQuery(raw)
	if err == nil {
		for name := range query {
			if isTrackingParam(name) {
				query.Del(name)
			}
		}
		return query.Encode()
	}

	var kept []string
	for part := range strings.SplitSeq(raw, "&") {
		name, _, _ := strings.Cut(part, "=")
		if unescaped, err := url.QueryUnescape(name); err == nil {
			name = unescaped
		}
		if part != "" && !isTrackingParam(name) {
			kept = append(kept, part)
		}
	}

	return strings.Join(kept, "&")
}

func isTrackingParam(name string) bool {
	name = strings.ToLower(name)
	if slices.Contains(trackingParams, name) {
		return true
	}

	for _, prefix := range trackingPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}

	return false
}

// Resolve turns a possibly relative link into an absolute URL.
func Resolve(base *url.URL, link string) string {
	ref, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return ""
	}
	if base == nil {
		return ref.String()
	}

	return base.ResolveReference(ref).String()
}

// webURL resolves link against base and keeps it only when it is an http(s)
// URL: feeds and pages also hold javascript:, data: and mailto: links, which
// must never reach a page as a site or image link.
func webURL(base *url.URL, link string) string {
	if strings.TrimSpace(link) == "" {
		return ""
	}
	resolved := Resolve(base, link)
	u, err := url.Parse(resolved)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}

	return resolved
}

// usableCanonical reports whether a <link rel=canonical> target may replace
// the article's own URL. Sites that point every page at their home page would
// otherwise turn all their articles into duplicates of one another.
func usableCanonical(canonical, articleURL string) bool {
	c, err := url.Parse(canonical)
	if err != nil || c.Host == "" {
		return false
	}
	a, err := url.Parse(articleURL)
	if err != nil {
		return false
	}

	isRoot := func(path string) bool { return strings.Trim(path, "/") == "" }

	return !isRoot(c.Path) || isRoot(a.Path)
}
