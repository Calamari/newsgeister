package ingest

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/jimsmart/grobotstxt"
)

const maxRobotsBytes = 512 << 10

// robotsRetryAfter is how long a robots.txt that answered with a server error
// (and so disallows everything) is kept before asking again.
const robotsRetryAfter = 10 * time.Minute

// robots is an origin's robots.txt, matched with grobotstxt, a port of
// Google's reference parser (RFC 9309: on equally specific rules, allow wins).
type robots struct {
	body        string
	allowAll    bool
	disallowAll bool
}

func (r robots) allows(agent, url string) bool {
	switch {
	case r.allowAll:
		return true
	case r.disallowAll:
		return false
	default:
		return grobotstxt.AgentAllowed(r.body, agent, url)
	}
}

// robotsCache keeps each origin's robots.txt in memory.
type robotsCache struct {
	ttl time.Duration

	mu      sync.Mutex
	entries map[string]robotsEntry
}

type robotsEntry struct {
	rules   robots
	expires time.Time
}

func newRobotsCache(ttl time.Duration) *robotsCache {
	return &robotsCache{ttl: ttl, entries: map[string]robotsEntry{}}
}

func (c *robotsCache) get(origin string) (robots, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[origin]
	if !ok || time.Now().After(entry.expires) {
		return robots{}, false
	}

	return entry.rules, true
}

func (c *robotsCache) put(origin string, rules robots, ttl time.Duration) {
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
	c.entries[origin] = robotsEntry{rules: rules, expires: now.Add(min(ttl, c.ttl))}
}

// fetchRobots reads an origin's robots.txt as RFC 9309 says: a 4xx means no
// restrictions, a 5xx disallows everything for now. It returns how long to
// keep the answer.
func (c *Client) fetchRobots(ctx context.Context, origin string) (robots, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/robots.txt", nil)
	if err != nil {
		return robots{}, 0, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	res, err := c.robotsHTTP.Do(req)
	if err != nil {
		return robots{}, 0, err
	}
	defer res.Body.Close()

	switch {
	case res.StatusCode >= 500:
		return robots{disallowAll: true}, robotsRetryAfter, nil
	case res.StatusCode < 200 || res.StatusCode > 299:
		return robots{allowAll: true}, c.cfg.RobotsTTL, nil
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxRobotsBytes))
	if err != nil {
		return robots{}, 0, err
	}

	return robots{body: string(body)}, c.cfg.RobotsTTL, nil
}
