package images

import (
	"net/netip"
	"sync"
	"time"

	"go.laravel.com/rate"
	"go.laravel.com/web"
	xrate "golang.org/x/time/rate"
)

// Limiter limits each client's requests in this process's memory: a
// token bucket per address (per /64 for IPv6, which a client gets whole),
// refilled at PerSecond up to Burst. Unlike middleware.Throttle it writes
// nothing to the cache store, so a page of tiles costs no database
// writes. Each web process counts on its own.
type Limiter struct {
	PerSecond float64
	Burst     int
	// MaxClients bounds the addresses kept; at it, the idle ones are
	// forgotten, and with too few of those a tenth of the rest.
	MaxClients int

	mu      sync.Mutex
	clients map[string]*bucket
	swept   time.Time
}

type bucket struct {
	limiter *xrate.Limiter
	seen    time.Time
}

// idle is how long an address keeps its bucket without a request: by then
// it is full again anyway.
const idle = 10 * time.Minute

// NewLimiter returns a limiter of perSecond requests a second per client,
// with bursts of burst.
func NewLimiter(perSecond float64, burst int) *Limiter {
	return &Limiter{PerSecond: perSecond, Burst: burst, MaxClients: 100_000, clients: map[string]*bucket{}}
}

// Handle answers 429 with Retry-After to a client over its limit.
func (l *Limiter) Handle(r *web.Request, next web.Next) *web.Response {
	if !l.Allow(clientKey(r.IP()), time.Now()) {
		return web.Fail(&rate.TooManyAttemptsError{Limit: l.Burst, RetryAfter: time.Second})
	}

	return next(r)
}

// Allow takes a token from key's bucket at now.
func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > time.Minute || len(l.clients) >= l.MaxClients {
		l.sweep(now)
	}
	b, ok := l.clients[key]
	if !ok {
		b = &bucket{limiter: xrate.NewLimiter(xrate.Limit(l.PerSecond), l.Burst)}
		l.clients[key] = b
	}
	b.seen = now

	return b.limiter.AllowN(now, 1)
}

func (l *Limiter) sweep(now time.Time) {
	l.swept = now
	for key, b := range l.clients {
		if now.Sub(b.seen) > idle {
			delete(l.clients, key)
		}
	}
	// Still full: forget a tenth, whichever, so the next sweep is far.
	for key := range l.clients {
		if len(l.clients) < l.MaxClients*9/10 {
			break
		}
		delete(l.clients, key)
	}
}

// clientKey is the address a client is counted by: an IPv4 address, or an
// IPv6 address's /64.
func clientKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap()
	if addr.Is6() {
		prefix, _ := addr.Prefix(64)
		return prefix.String()
	}

	return addr.String()
}
