package ingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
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
// delay between requests to a host, robots.txt for every URL including
// redirect targets, a size limit, and no requests to private networks.
type Client struct {
	cfg        Config
	http       *http.Client
	robotsHTTP *http.Client
	polite     *Politeness
	robots     *robotsCache
	tdm        *tdmCache
	agentID    string
}

// maxRedirects is how many redirects Get follows.
const maxRedirects = 10

var ErrTooManyRedirects = errors.New("too many redirects")

// NewClient returns a client that shares its turns at each host with other
// processes through turns; nil keeps them per process.
func NewClient(cfg Config, turns HostTurns) *Client {
	transport := newTransport(cfg)
	agentID, _, _ := strings.Cut(cfg.UserAgent, "/")
	// A turn covers a robots.txt fetch, the delay and the request.
	hold := 3*cfg.Timeout + cfg.HostDelay

	return &Client{
		cfg: cfg,
		// Get follows redirects itself, so that each target gets its
		// robots.txt check and its host's turn.
		http: &http.Client{
			Timeout:   cfg.Timeout,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		// RFC 9309: follow at least five redirects for robots.txt.
		robotsHTTP: &http.Client{
			Timeout:   cfg.Timeout,
			Transport: transport,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return ErrTooManyRedirects
				}
				return nil
			},
		},
		polite:  NewPoliteness(cfg.HostDelay, hold, turns),
		robots:  newRobotsCache(cfg.RobotsTTL),
		tdm:     newTDMCache(cfg.RobotsTTL),
		agentID: agentID,
	}
}

// Get fetches rawURL when robots.txt allows it, following redirects. A 304 is
// returned as a response; any other status outside 2xx is an *HTTPError.
// With maxWait > 0, Get gives up with a *BusyError when the host stays busy
// that long.
//
// A redirect within the host waits out the host delay in the same turn; a
// redirect to another host ends the turn and waits for one at that host.
func (c *Client) Get(ctx context.Context, rawURL string, header http.Header, maxWait time.Duration) (*Response, error) {
	return c.GetUpTo(ctx, rawURL, header, maxWait, c.cfg.MaxBodyBytes)
}

// GetUpTo is Get with a body limit of its own instead of MaxBodyBytes:
// pictures may be larger than pages.
func (c *Client) GetUpTo(ctx context.Context, rawURL string, header http.Header, maxWait time.Duration, maxBytes int64) (*Response, error) {
	u, err := webTarget(rawURL)
	if err != nil {
		return nil, err
	}

	release, err := c.polite.Acquire(ctx, u.Hostname(), maxWait)
	if err != nil {
		return nil, err
	}
	defer func() { release() }()

	for redirects := 0; ; redirects++ {
		if err := c.checkRobots(ctx, u); err != nil {
			return nil, err
		}
		res, next, err := c.do(ctx, u, header, maxBytes)
		if err != nil || next == nil {
			return res, err
		}
		if redirects == maxRedirects {
			return nil, ErrTooManyRedirects
		}

		if next.Hostname() == u.Hostname() {
			err = wait(ctx, c.cfg.HostDelay)
		} else {
			release()
			release = func() {}
			var nextRelease func()
			nextRelease, err = c.polite.Acquire(ctx, next.Hostname(), 0)
			if err == nil {
				release = nextRelease
			}
		}
		if err != nil {
			return nil, err
		}
		u = next
	}
}

func webTarget(rawURL string) (*url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedURL, rawURL)
	}

	return u, nil
}

// do sends one request. A redirect comes back as the URL to go to next.
func (c *Client) do(ctx context.Context, u *url.URL, header http.Header, maxBytes int64) (*Response, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)

	res, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusNotModified:
		return &Response{URL: u, StatusCode: res.StatusCode, Header: res.Header}, nil, nil
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		location := res.Header.Get("Location")
		if location == "" {
			return nil, nil, &HTTPError{StatusCode: res.StatusCode}
		}
		next, err := u.Parse(location)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: redirect to %q", ErrUnsupportedURL, location)
		}
		next, err = webTarget(next.String())
		return nil, next, err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, nil, &HTTPError{StatusCode: res.StatusCode}
	}
	if res.ContentLength > maxBytes {
		return nil, nil, ErrBodyTooLarge
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, nil, ErrBodyTooLarge
	}

	return &Response{URL: u, StatusCode: res.StatusCode, Header: res.Header, Body: body}, nil, nil
}

// checkRobots checks u against its origin's robots.txt, fetching the file
// first when it isn't cached. The caller holds the host's turn, so a fetch of
// robots.txt is followed by the host delay before the actual request.
func (c *Client) checkRobots(ctx context.Context, u *url.URL) error {
	origin := u.Scheme + "://" + u.Host
	rules, ok := c.robots.get(origin)
	if !ok {
		var ttl time.Duration
		var err error
		rules, ttl, err = c.fetchRobots(ctx, origin)
		if err != nil {
			return fmt.Errorf("robots.txt: %w", err)
		}
		c.robots.put(origin, rules, ttl)

		if err := wait(ctx, c.cfg.HostDelay); err != nil {
			return err
		}
	}

	if !rules.allows(c.agentID, u.String()) {
		return ErrRobotsDisallowed
	}

	return nil
}

// newTransport refuses connections to loopback, private and other
// non-public addresses, because article URLs come from third-party feeds.
//
// Requests go out directly. The environment's HTTP(S)_PROXY is ignored: with
// a proxy, the dial goes to the proxy and the target's address would never
// be checked. Only INGEST_HTTP_PROXY (Config.HTTPProxy) sends requests
// through a proxy, and then each target host is resolved and checked first.
// The proxy resolves the name again, so a host whose DNS answer changes in
// between could still slip through; without a proxy the dial itself is
// checked and nothing can.
func newTransport(cfg Config) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxIdleConnsPerHost = 2
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = dialer.DialContext

	if cfg.AllowPrivateNetworks {
		if cfg.HTTPProxy != nil {
			transport.Proxy = http.ProxyURL(cfg.HTTPProxy)
		}
		return transport
	}

	guard := ssrf.New(ssrf.WithAnyPort())
	proxies := map[string]bool{}
	if cfg.HTTPProxy != nil {
		proxies = proxyAddresses(cfg.HTTPProxy)
		transport.Proxy = func(req *http.Request) (*url.URL, error) {
			if err := checkPublicHost(req.Context(), guard, req.URL.Hostname()); err != nil {
				return nil, err
			}
			return cfg.HTTPProxy, nil
		}
	}
	dialer.Control = func(network, address string, conn syscall.RawConn) error {
		if proxies[address] {
			return nil
		}
		return guard.Safe(network, address, conn)
	}

	return transport
}

// checkPublicHost resolves host and refuses it when any of its addresses is
// not public.
func checkPublicHost(ctx context.Context, guard *ssrf.Guardian, host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		return guard.SafeAddr(ip.Unmap())
	}

	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return err
	}
	for _, addr := range addrs {
		if err := guard.SafeAddr(addr.Unmap()); err != nil {
			return fmt.Errorf("%s: %w", host, err)
		}
	}

	return nil
}

// proxyAddresses are the addresses the dialer may connect to although they
// are private: the configured proxy's, which is often on localhost.
func proxyAddresses(proxy *url.URL) map[string]bool {
	addresses := map[string]bool{}
	port := proxy.Port()
	if port == "" {
		port = "80"
		if proxy.Scheme == "https" {
			port = "443"
		}
	}
	ips, err := net.LookupHost(proxy.Hostname())
	if err != nil {
		return addresses
	}
	for _, ip := range ips {
		addresses[net.JoinHostPort(ip, port)] = true
	}

	return addresses
}
