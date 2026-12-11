package feature_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"go.laravel.com/mailtest"

	"app/digest"
	core "app/internal/digest"
)

// Schedulers and jobs that run at the same time, on committed data: one
// email per person and day whatever overlaps.
func TestConcurrentSchedulersAndJobsSendOneDigest(t *testing.T) {
	client := committing(t, map[string]string{})
	emails := mailtest.New(client)
	exec(t, client.Context(), `truncate digest_settings, digest_sends`)
	s := stamp()
	var readers []digestReader
	for i := range 5 {
		r := newDigestReader(t, client, fmt.Sprintf("dg_%d_%d", s, i))
		readers = append(readers, r)
		for j, title := range []string{"Tram", "Library", "Market"} {
			id := addStory(t, client, fixtureStory{Source: r.Sources[j], Title: fmt.Sprintf("%s %d", title, s), Facts: 80})
			exec(t, client.Context(), `update items set published_at = now() - interval '2 hours', ready_at = now() - interval '1 hour' where id = $1`, id)
		}
		turnOn(t, client, r.ID, digest.Choice{})
		dueNow(t, client, r.ID)
	}

	// Four schedulers in the same minute.
	now := time.Now()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := digest.QueueDueAt(client.Context(), now); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(digestEmails(emails)); n != len(readers) {
		t.Fatalf("%d emails for %d people", n, len(readers))
	}

	// Four jobs at once for one queued digest (a retry racing a duplicate).
	r := readers[0]
	day := core.DayOf(now, berlin()).AddDays(5)
	exec(t, client.Context(), `insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		values ($1, $2::date, $3, 'queued', now(), now())`, r.ID, day.String(), now.UTC())
	fresh := addStory(t, client, fixtureStory{Source: r.Sources[0], Title: fmt.Sprintf("Fresh %d", s), Facts: 80})
	exec(t, client.Context(), `update items set ready_at = now() where id = $1`, fresh)
	for range 4 {
		wg.Go(func() {
			if err := digest.SendAt(client.Context(), r.ID, day, time.Now()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(digestEmails(emails)); n != len(readers)+1 {
		t.Errorf("%d emails after four jobs at once, want %d", n, len(readers)+1)
	}
}

func berlin() *time.Location {
	loc, _ := core.LoadTimezone("Europe/Berlin")

	return loc
}
