package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// TDM is a text and data mining reservation under the W3C TDM Reservation
// Protocol (TDMRep), the machine-readable opt-out of § 44b (3) UrhG and
// Art. 4 (3) of the DSM Directive (ADR 0009).
type TDM struct {
	// Reserved: the rightsholder reserves text and data mining.
	Reserved bool
	// Policy is the address of the rightsholder's licensing policy, if
	// they name one.
	Policy string
	// Set: a rule, header or meta tag gave a value. An unset reservation
	// is no reservation.
	Set bool
}

// override returns t with what next sets: later techniques supersede
// earlier ones, and an absent field doesn't reset a value (TDMRep §3).
func (t TDM) override(next TDM) TDM {
	if !next.Set {
		return t
	}
	if !next.Reserved {
		next.Policy = ""
	}

	return next
}

// reservation reads a tdm-reservation value: "1" reserves, "0" doesn't,
// anything else is a protocol error and leaves the value unset.
func reservation(value, policy string) TDM {
	switch strings.TrimSpace(value) {
	case "1":
		return TDM{Reserved: true, Policy: policyLink(policy), Set: true}
	case "0":
		return TDM{Set: true}
	default:
		return TDM{}
	}
}

// policyLink keeps a policy address only when it is an http(s) link of a
// sensible length: it is shown to admins as a link.
func policyLink(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(raw) > 2000 {
		return ""
	}

	return u.String()
}

// TDMFromHeader reads the tdm-reservation and tdm-policy response headers.
func TDMFromHeader(header http.Header) TDM {
	return reservation(header.Get("tdm-reservation"), header.Get("tdm-policy"))
}

// TDMFromHTML reads <meta name="tdm-reservation"> and <meta
// name="tdm-policy"> in a page's head.
func TDMFromHTML(page []byte, contentType string) TDM {
	reader, err := charset.NewReader(bytes.NewReader(page), contentType)
	if err != nil {
		return TDM{}
	}
	tokens := html.NewTokenizer(reader)
	var value, policy string
	found := false
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			if !found {
				return TDM{}
			}
			return reservation(value, policy)
		case html.EndTagToken:
			if name, _ := tokens.TagName(); string(name) == "head" {
				if !found {
					return TDM{}
				}
				return reservation(value, policy)
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := tokens.TagName()
			if string(name) == "body" {
				if !found {
					return TDM{}
				}
				return reservation(value, policy)
			}
			if string(name) != "meta" || !hasAttr {
				continue
			}
			var metaName, content string
			for {
				key, val, more := tokens.TagAttr()
				switch strings.ToLower(string(key)) {
				case "name":
					metaName = strings.ToLower(strings.TrimSpace(string(val)))
				case "content":
					content = string(val)
				}
				if !more {
					break
				}
			}
			switch metaName {
			case "tdm-reservation":
				value, found = content, true
			case "tdm-policy":
				policy = content
			}
		}
	}
}

// tdmRule is one entry of /.well-known/tdmrep.json.
type tdmRule struct {
	Location    string `json:"location"`
	Reservation any    `json:"tdm-reservation"`
	Policy      string `json:"tdm-policy"`
	pattern     *regexp.Regexp
}

// tdmFile is an origin's tdmrep.json. An origin without one (or with one
// we can't read) has no rules: no reservation from the file.
type tdmFile struct {
	rules []tdmRule
}

// parseTDMFile reads a tdmrep.json: a JSON array of rules. Rules with a
// location we can't match are dropped.
func parseTDMFile(body []byte) (tdmFile, error) {
	var rules []tdmRule
	if err := json.Unmarshal(body, &rules); err != nil {
		return tdmFile{}, err
	}
	kept := rules[:0]
	for _, rule := range rules {
		if pattern, err := tdmPattern(rule.Location); err == nil {
			rule.pattern = pattern
			kept = append(kept, rule)
		}
	}

	return tdmFile{rules: kept}, nil
}

// tdmPattern compiles a TDMRep location: a path prefix in which * stands
// for any characters and a final $ anchors the end, as robots.txt rules.
func tdmPattern(location string) (*regexp.Regexp, error) {
	if !strings.HasPrefix(location, "/") {
		return nil, errors.New("tdmrep: a location starts with /")
	}
	anchored := strings.HasSuffix(location, "$")
	location = strings.TrimSuffix(location, "$")
	parts := strings.Split(location, "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	expr := "^" + strings.Join(parts, ".*")
	if anchored {
		expr += "$"
	}

	return regexp.Compile(expr)
}

// match returns the first rule matching u's path and query: "the most
// specific match is the first in sequence".
func (f tdmFile) match(u *url.URL) TDM {
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	for _, rule := range f.rules {
		if !rule.pattern.MatchString(path) {
			continue
		}
		var value string
		switch v := rule.Reservation.(type) {
		case float64:
			value = map[float64]string{0: "0", 1: "1"}[v]
		case string:
			value = v
		}
		return reservation(value, rule.Policy)
	}

	return TDM{}
}

const maxTDMFileBytes = 256 << 10

// ErrTDMUnknown is returned while an origin's tdmrep.json can't be read for
// a reason that may pass: a server error, a timeout, a network error. Until
// the file is known, nothing of the origin's pages may be stored or read by
// a model, so the item waits and is tried again (ProcessItem's backoff).
var ErrTDMUnknown = errors.New("the site's tdmrep.json can't be read now, so whether it reserves text and data mining is unknown")

// tdmUnknownFor is how long an origin's file stays unknown after a failed
// read before it is fetched again: the other items of the origin wait
// without asking the site meanwhile.
const tdmUnknownFor = 2 * time.Minute

// tdmCache keeps each origin's tdmrep.json in memory, as robots.txt.
type tdmCache struct {
	ttl time.Duration

	mu      sync.Mutex
	entries map[string]tdmEntry
}

type tdmEntry struct {
	file tdmFile
	// err is why the file is unknown (ErrTDMUnknown).
	err     error
	expires time.Time
}

func newTDMCache(ttl time.Duration) *tdmCache {
	return &tdmCache{ttl: ttl, entries: map[string]tdmEntry{}}
}

func (c *tdmCache) get(origin string) (tdmFile, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[origin]
	if !ok || time.Now().After(entry.expires) {
		return tdmFile{}, nil, false
	}

	return entry.file, entry.err, true
}

func (c *tdmCache) put(origin string, file tdmFile, err error, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if len(c.entries) > 10_000 {
		for key, entry := range c.entries {
			if now.After(entry.expires) {
				delete(c.entries, key)
			}
		}
	}
	c.entries[origin] = tdmEntry{file: file, err: err, expires: now.Add(min(ttl, c.ttl))}
}

// TDMFile returns the reservation that rawURL's origin declares in its
// /.well-known/tdmrep.json, fetched like any page (user agent, robots.txt,
// the host's turn) and kept for RobotsTTL. A missing, forbidden or
// unparseable file declares nothing. A server error, a timeout or a
// network error leave it unknown: ErrTDMUnknown is returned, and kept for
// tdmUnknownFor, for the caller to try again later. A busy host (our own
// politeness) is returned as it is.
func (c *Client) TDMFile(ctx context.Context, rawURL string, maxWait time.Duration) (TDM, error) {
	u, err := webTarget(rawURL)
	if err != nil {
		return TDM{}, err
	}
	origin := u.Scheme + "://" + u.Host
	file, err, ok := c.tdm.get(origin)
	if !ok {
		var ttl time.Duration
		file, ttl, err = c.fetchTDMFile(ctx, origin, maxWait)
		if errors.Is(err, ErrTDMUnknown) {
			c.tdm.put(origin, tdmFile{}, err, ttl)
		} else if err == nil {
			c.tdm.put(origin, file, nil, ttl)
		}
	}
	if err != nil {
		return TDM{}, err
	}

	return file.match(u), nil
}

func (c *Client) fetchTDMFile(ctx context.Context, origin string, maxWait time.Duration) (tdmFile, time.Duration, error) {
	header := http.Header{}
	header.Set("Accept", "application/json")
	res, err := c.Get(ctx, origin+"/.well-known/tdmrep.json", header, maxWait)
	var busy *BusyError
	switch {
	case errors.As(err, &busy):
		return tdmFile{}, 0, err
	case err != nil && IsPermanent(err):
		// Not there, not allowed (robots.txt) or not usable: no rules.
		return tdmFile{}, c.cfg.RobotsTTL, nil
	case err != nil:
		// A server error, a timeout, the network: not known yet.
		return tdmFile{}, tdmUnknownFor, fmt.Errorf("%w: %w", ErrTDMUnknown, err)
	}
	if res.StatusCode == http.StatusNotModified || len(res.Body) > maxTDMFileBytes {
		return tdmFile{}, c.cfg.RobotsTTL, nil
	}
	file, err := parseTDMFile(res.Body)
	if err != nil {
		return tdmFile{}, c.cfg.RobotsTTL, nil
	}

	return file, c.cfg.RobotsTTL, nil
}
