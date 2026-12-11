package feature_test

import (
	"fmt"
	"net/url"
	"sync"
	"testing"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/queuetest"

	"app/social"
	"app/tests"
)

// These tests send requests at the same time, so they run without the test
// transaction, on the committing database; handles carry a stamp so runs
// don't meet.

func stamp() int64 { return time.Now().UnixNano() % 1_000_000_000 }

// committing is NewCommitting with the database cache, emptied: user ids
// come back after a test truncates users, and the rate limiter's counts
// for an id must not.
func committing(t *testing.T, env map[string]string) *laraveltest.Client {
	t.Helper()
	env["CACHE_STORE"] = "database"
	client := tests.NewCommitting(t, laraveltest.Env(env))
	if err := cache.Flush(client.Context()); err != nil {
		t.Fatal(err)
	}

	return client
}

// Six requests of five addresses each at once: the daily email limit of 10
// holds exactly.
func TestTheEmailLimitHoldsUnderConcurrentRequests(t *testing.T) {
	client := committing(t, map[string]string{})
	mailtest.New(client)
	jobs := queuetest.New(client, queuetest.Only(social.DeliverInvite{}))
	s := stamp()
	mara := person(t, client, fmt.Sprintf("racer_%d", s))
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for g := range 6 {
		wg.Go(func() {
			emails := []string{}
			for i := range 5 {
				emails = append(emails, fmt.Sprintf("r%d_%d_%d@example.org", s, g, i))
			}
			res := client.NewBrowser().ActingAs(&mara).PostJSON("/recommendations", recommendBody{Emails: emails})
			mu.Lock()
			defer mu.Unlock()
			if res.Status == 200 {
				ok++
			}
		})
	}
	wg.Wait()
	if n := len(jobs.Pushed[social.DeliverInvite]()); n != 10 || ok != 2 {
		t.Errorf("%d requests went through with %d addresses queued, want 2 with 10", ok, n)
	}
}

// Forty comments at once against a daily limit of 5 (set below the 10 a
// minute): exactly 5 are stored.
func TestTheCommentLimitHoldsUnderConcurrentRequests(t *testing.T) {
	client := committing(t, map[string]string{"COMMENTS_PER_DAY": "5"})
	s := stamp()
	mara, jonas := person(t, client, fmt.Sprintf("cm_%d", s)), person(t, client, fmt.Sprintf("cj_%d", s))
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Busy")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story})
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			client.NewBrowser().ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID),
				map[string]any{"body": fmt.Sprintf("Comment %d", i)})
		})
	}
	wg.Wait()
	var n int
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select count(*) from comments where user_id = $1`, jonas.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("%d comments stored, want exactly the daily limit of 5", n)
	}
}

// Sign-up is closed and six people who opened the same single-use link sign
// up at once: one account, the others are told the invite was used.
func TestOneInviteLinkMakesOneAccountWhileSignUpIsClosed(t *testing.T) {
	client := committing(t, map[string]string{"REGISTRATION_OPEN": "false"})
	mailtest.New(client)
	s := stamp() % 1_000_000
	mara := person(t, client, fmt.Sprintf("inviter_%d", s))
	link := client.ActingAs(&mara).From("/friends").Post("/invite-links", nil).Flash[string]("inviteLink")
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	var browsers []*laraveltest.Client
	for range 6 {
		b := client.NewBrowser()
		b.Get(u.Path).AssertOK()
		browsers = append(browsers, b)
	}
	var wg sync.WaitGroup
	for i, b := range browsers {
		wg.Go(func() {
			b.From("/register").Post("/register", signUp(fmt.Sprintf("n%d_%d", s, i), fmt.Sprintf("n%d_%d@example.org", s, i)))
		})
	}
	wg.Wait()
	var n int
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select count(*) from users where handle like $1`, fmt.Sprintf("n%d\\_%%", s)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d accounts from one single-use invite link, want 1", n)
	}
}
