package store_test

import (
	"testing"
	"time"

	"app/internal/store"
)

func TestRedispatchChangesOnlyTheDispatchTime(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct{ payload, want string }{
		{
			`{"version":1,"id":"a","job":"jobs.Ping","data":{"dispatched_at":5,"job":"x"},"dispatched_at":7,"trace":{"t":"1"}}`,
			`{"version":1,"id":"a","job":"jobs.Ping","data":{"dispatched_at":5,"job":"x"},"dispatched_at":1800000000,"trace":{"t":"1"}}`,
		},
		{
			`{"version":1,"id":"a","job":"jobs.Ping","data":{}}`,
			`{"version":1,"id":"a","job":"jobs.Ping","data":{},"dispatched_at":1800000000}`,
		},
	} {
		got, name, err := store.Redispatch(c.payload, now)
		if err != nil || got != c.want || name != "jobs.Ping" {
			t.Errorf("Redispatch(%s) = %s, %q, %v; want %s", c.payload, got, name, err, c.want)
		}
	}
	for _, bad := range []string{``, `[]`, `{"job":`, `"x"`} {
		if _, _, err := store.Redispatch(bad, now); err == nil {
			t.Errorf("Redispatch(%q) took a payload that isn't a job", bad)
		}
	}
}
