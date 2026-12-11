package main

import (
	"slices"
	"strings"
	"testing"
)

func TestArguments(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"worker", "digest"}, "worker queue:work --queue=digest --concurrency=2"},
		{[]string{"worker", "digest", "--concurrency=4", "--stop-when-empty"}, "worker queue:work --queue=digest --concurrency=4 --stop-when-empty"},
		{[]string{"worker", "agent", "--sleep=250ms"}, "worker agent:work --sleep=250ms"},
		{[]string{"worker", "--queue=enrich"}, "worker queue:work --queue=enrich"},
	} {
		if got := strings.Join(arguments(c.in), " "); got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
	all := arguments([]string{"worker", "--stop-when-empty"})
	if all[1] != "queue:work" || !slices.ContainsFunc(all, func(a string) bool { return strings.HasPrefix(a, "--queue=mail,privacy,billing,digest,") }) {
		t.Errorf("%q", all)
	}
}
