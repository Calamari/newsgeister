package images

import (
	"testing"
	"time"
)

func TestTheLimiterCountsEachClientInMemory(t *testing.T) {
	l := NewLimiter(10, 20)
	now := time.Now()
	for i := range 20 {
		if !l.Allow("203.0.113.7", now) {
			t.Fatalf("request %d of the burst refused", i+1)
		}
	}
	if l.Allow("203.0.113.7", now) {
		t.Error("the 21st request in the same instant went through")
	}
	if !l.Allow("203.0.113.8", now) {
		t.Error("another client was refused")
	}
	if !l.Allow("203.0.113.7", now.Add(200*time.Millisecond)) {
		t.Error("the bucket didn't refill at 10 a second")
	}
}

func TestIdleClientsAreForgotten(t *testing.T) {
	l := NewLimiter(10, 20)
	l.MaxClients = 3
	now := time.Now()
	for _, ip := range []string{"a", "b", "c", "d", "e"} {
		l.Allow(ip, now)
	}
	if len(l.clients) > 3 {
		t.Errorf("%d clients kept, at most 3", len(l.clients))
	}
	l.Allow("f", now.Add(time.Hour))
	if len(l.clients) != 1 {
		t.Errorf("%d clients kept after an idle hour, want 1", len(l.clients))
	}
}

func TestIPv6ClientsAreCountedByTheirPrefix(t *testing.T) {
	if a, b := clientKey("2001:db8:1:2::1"), clientKey("2001:db8:1:2:ffff::9"); a != b {
		t.Errorf("one /64 counted as %s and %s", a, b)
	}
	if clientKey("::ffff:198.51.100.4") != "198.51.100.4" {
		t.Error(clientKey("::ffff:198.51.100.4"))
	}
}
