package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"code.dny.dev/ssrf"
)

var (
	ErrRobotsDisallowed = errors.New("disallowed by robots.txt")
	ErrBodyTooLarge     = errors.New("response body too large")
	ErrUnsupportedURL   = errors.New("unsupported URL")
)

// HTTPError is a response with a status the caller can't use.
type HTTPError struct {
	StatusCode int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("HTTP %d %s", e.StatusCode, http.StatusText(e.StatusCode))
}

// Response is a fetched document, read into memory.
type Response struct {
	// URL is where the request ended up, after redirects.
	URL        *url.URL
	StatusCode int
	Header     http.Header
	Body       []byte
}

// Client fetches feeds and articles: one request per host at a time, a
// delay between requests to a host, robots.txt, a size limit, and no
// requests to private networks.
type Client struct {
	cfg     Config
	http    *http.Client
	polite  *Politeness
	robots  *robotsCache
	agentID string
}

func NewClient(cfg Config) *Client {
	httpClient := &http.Client{
		Timeout:   cfg.Timeout,
		Transport: newTransport(cfg),
	}
	agentID, _, _ := strings.Cut(cfg.UserAgent, "/")

	return &Client{
		cfg:     cfg,
		http:    httpClient,
		polite:  NewPoliteness(cfg.HostDelay),
		robots:  newRobotsCache(cfg.RobotsTTL),
		agentID: agentID,
	}
}

// Get fetches rawURL when robots.txt allows it. A 304 is returned as a
// response; any other status outside 2xx is an *HTTPError. With maxWait > 0,
// Get gives up with a *BusyError when the host stays busy that long.
func (c *Client) Get(ctx context.Context, rawURL string, header http.Header, maxWait time.Duration) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedURL, rawURL)
	}

	release, err := c.polite.Acquire(ctx, u.Hostname(), maxWait)
	if err != nil {
		return nil, err
	}
	defer release()

	allowed, err := c.allowedByRobots(ctx, u)
	if err != nil {
		return nil, fmt.Errorf("robots.txt: %w", err)
	}
	if !allowed {
		return nil, ErrRobotsDisallowed
	}

	return c.do(ctx, u, header)
}

func (c *Client) do(ctx context.Context, u *url.URL, header http.Header) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode == http.StatusNotModified {
		return &Response{URL: res.Request.URL, StatusCode: res.StatusCode, Header: res.Header}, nil
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, &HTTPError{StatusCode: res.StatusCode}
	}
	if res.ContentLength > c.cfg.MaxBodyBytes {
		return nil, ErrBodyTooLarge
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > c.cfg.MaxBodyBytes {
		return nil, ErrBodyTooLarge
	}

	return &Response{URL: res.Request.URL, StatusCode: res.StatusCode, Header: res.Header, Body: body}, nil
}

// allowedByRobots checks u against its host's robots.txt, fetching the file
// first when it isn't cached. The caller holds the host's turn, so a fetch of
// robots.txt is followed by the host delay before the actual request.
func (c *Client) allowedByRobots(ctx context.Context, u *url.URL) (bool, error) {
	origin := u.Scheme + "://" + u.Host
	rules, ok := c.robots.get(origin)
	if !ok {
		var ttl time.Duration
		var err error
		rules, ttl, err = c.fetchRobots(ctx, origin)
		if err != nil {
			return false, err
		}
		c.robots.put(origin, rules, ttl)

		if err := sleep(ctx, c.cfg.HostDelay); err != nil {
			return false, err
		}
	}

	return rules.allows(c.agentID, u.String()), nil
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}

	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// newTransport refuses connections to loopback, private and other
// non-public addresses, because article URLs come from third-party feeds.
// The HTTPS proxy of the environment, if any, stays reachable.
func newTransport(cfg Config) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}

	if !cfg.AllowPrivateNetworks {
		guard := ssrf.New(ssrf.WithAnyPort())
		proxies := proxyAddresses()
		dialer.Control = func(network, address string, conn syscall.RawConn) error {
			if proxies[address] {
				return nil
			}
			return guard.Safe(network, address, conn)
		}
	}

	transport.DialContext = dialer.DialContext
	transport.MaxIdleConnsPerHost = 2

	return transport
}

func proxyAddresses() map[string]bool {
	addresses := map[string]bool{}
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		u, err := url.Parse(os.Getenv(name))
		if err != nil || u.Host == "" {
			continue
		}

		port := u.Port()
		if port == "" {
			port = "80"
		}
		ips, err := net.LookupHost(u.Hostname())
		if err != nil {
			continue
		}
		for _, ip := range ips {
			addresses[net.JoinHostPort(ip, port)] = true
		}
	}

	return addresses
}
