package feature_test

// Regression tests for the phase 7 review of the morning digest: the
// outbox, the story links' scanners and limits, the stream's read state in
// the digest's order, Settings saved while a digest is due, the commands'
// environments and the unsubscribe limits.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/queuetest"

	"app/digest"
	core "app/internal/digest"
	"app/internal/rank"
	"app/models"
	"app/services"
	"app/tests"
)

// providerMail is a provider that takes the email's ID as its idempotency
// key, as Resend does: a second delivery with the same ID sends nothing.
// fail refuses deliveries; hold, when set, keeps each delivery waiting
// until it is closed, after saying so on entered.
type providerMail struct {
	mu       sync.Mutex
	attempts []string
	accepted map[string]*mail.Email
	fail     atomic.Bool
	hold     chan struct{}
	entered  chan struct{}
}

func (p *providerMail) Send(_ context.Context, email *mail.Email) error {
	if p.hold != nil {
		p.entered <- struct{}{}
		<-p.hold
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attempts = append(p.attempts, email.ID)
	if p.fail.Load() {
		return fmt.Errorf("421 %s: try again later", email.To[0].Email)
	}
	if p.accepted == nil {
		p.accepted = map[string]*mail.Email{}
	}
	if _, ok := p.accepted[email.ID]; !ok {
		p.accepted[email.ID] = email
	}

	return nil
}

func (p *providerMail) state() (attempts []string, delivered int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Clone(p.attempts), len(p.accepted)
}

func withProvider(p *providerMail) func(*laravel.Options) {
	return func(o *laravel.Options) {
		register := o.Register
		o.Register = func(app *laravel.Registrar) error {
			if err := register(app); err != nil {
				return err
			}
			app.Mailer("provider", p)
			return nil
		}
	}
}

var providerEnv = laraveltest.Env(map[string]string{"MAIL_MAILER": "provider"})

func digestOpens(t *testing.T, client *laraveltest.Client, userID int64) int {
	t.Helper()
	var n int
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select count(*) from events where kind = 'open' and user_id = $1 and meta ->> 'from' = 'digest'`, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}

	return n
}

func sendRow(t *testing.T, client *laraveltest.Client, userID int64) (status, reason string, attempts int) {
	t.Helper()
	err := db.From(client.Context()).QueryRowContext(client.Context(), `
		select status, coalesce(reason, ''), attempts from digest_sends where user_id = $1 order by local_date desc limit 1`, userID).
		Scan(&status, &reason, &attempts)
	if err != nil {
		t.Fatal(err)
	}

	return status, reason, attempts
}

// M1 / R2: whatever fails after the provider took the email (here marking
// it sent), every retry delivers the stored email under the same ID, so
// the provider sends one email.
func TestAFailureAfterTheProviderTookTheDigestSendsOneEmail(t *testing.T) {
	provider := &providerMail{}
	client := tests.NewWith(t, withProvider(provider), providerEnv)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	queuetest.New(client, queuetest.Only(digest.Send{}))
	runScheduler(t, client)
	// Marking it sent fails (a lost connection, a failed commit, the job's
	// timeout after the provider's answer).
	exec(t, client.Context(), `alter table digest_sends add constraint review_not_sent check (status <> 'sent') not valid`)
	day, _ := core.ParseDay("2026-12-10")
	for i := range 4 {
		client.TravelTo(berlinMorning.Add(time.Duration(i)*10*time.Minute + time.Minute))
		if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err == nil {
			t.Errorf("attempt %d: marking it sent can't have worked", i+1)
		}
	}
	attempts, delivered := provider.state()
	if len(attempts) != 4 || delivered != 1 {
		t.Fatalf("%d deliveries, %d emails", len(attempts), delivered)
	}
	for _, id := range attempts {
		if id != attempts[0] {
			t.Fatalf("the deliveries carried different IDs: %q", attempts)
		}
	}
	// Once it can be marked, the next retry does so, and still one email.
	exec(t, client.Context(), `alter table digest_sends drop constraint review_not_sent`)
	client.TravelTo(berlinMorning.Add(time.Hour))
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := sendRow(t, client, ana.ID); status != "sent" {
		t.Errorf("status %s", status)
	}
	if _, delivered := provider.state(); delivered != 1 {
		t.Errorf("%d emails", delivered)
	}
	var stored int
	_ = db.From(client.Context()).QueryRowContext(client.Context(), `select count(*) from digest_sends where email is not null`).Scan(&stored)
	if stored != 0 {
		t.Error("a sent digest keeps its stored email")
	}
}

// M1: no transaction or row lock is held while the provider takes its
// time.
func TestAProviderThatHangsHoldsNoTransaction(t *testing.T) {
	provider := &providerMail{hold: make(chan struct{}), entered: make(chan struct{}, 1)}
	client := tests.NewCommittingWith(t, withProvider(provider), providerEnv)
	exec(t, client.Context(), `truncate digest_settings, digest_sends`)
	r := newDigestReader(t, client, fmt.Sprintf("hang_%d", stamp()))
	id := addStory(t, client, fixtureStory{Source: r.Sources[0], Title: "Tram", Facts: 80})
	exec(t, client.Context(), `update items set published_at = now() - interval '2 hours', ready_at = now() - interval '1 hour' where id = $1`, id)
	turnOn(t, client, r.ID, digest.Choice{})
	now := time.Now()
	day := core.DayOf(now, berlin())
	exec(t, client.Context(), `insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		values ($1, $2::date, $3, 'queued', now(), now())`, r.ID, day.String(), now.UTC())

	done := make(chan error, 1)
	go func() { done <- digest.SendAt(client.Context(), r.ID, day, now) }()
	select {
	case <-provider.entered:
	case err := <-done:
		t.Fatalf("SendAt returned before delivering: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the delivery never started")
	}
	var idle int
	if err := db.From(client.Context()).QueryRowContext(client.Context(), `
		select count(*) from pg_stat_activity where datname = current_database() and state like 'idle in transaction%'`).Scan(&idle); err != nil {
		t.Fatal(err)
	}
	locked := db.Transaction(client.Context(), func(ctx context.Context) error {
		var status string
		return db.From(ctx).QueryRowContext(ctx, `select status from digest_sends where user_id = $1 for update nowait`, r.ID).Scan(&status)
	})
	close(provider.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if idle != 0 || locked != nil {
		t.Errorf("during the delivery: %d connections idle in a transaction; locking the row: %v", idle, locked)
	}
	if status, _, _ := sendRow(t, client, r.ID); status != "sent" {
		t.Errorf("status %s", status)
	}
}

// M1 / m2 / R4: a delivery the provider refused waits for its job's
// backoff; the scheduler's sweep doesn't run ahead of it. A digest whose
// job is gone is delivered again by the sweep, under the same ID.
func TestTheSweepRedeliversWithTheSameIDAndLeavesTheBackoffAlone(t *testing.T) {
	provider := &providerMail{}
	provider.fail.Store(true)
	client := tests.NewWith(t, withProvider(provider), providerEnv)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(2)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	queued := queuetest.New(client, queuetest.Only(digest.Send{}))
	runScheduler(t, client)
	day, _ := core.ParseDay("2026-12-10")
	// The job's attempts at +1, +6 and +21 minutes (backoff 1, 5, 15).
	for _, after := range []time.Duration{time.Minute, 6 * time.Minute, 21 * time.Minute} {
		client.TravelTo(berlinMorning.Add(after))
		_ = digest.SendAt(client.Context(), ana.ID, day, client.Now())
	}
	// Its next is at +51 (backoff 30); the scheduler runs every minute.
	for m := 22; m <= 51; m++ {
		client.TravelTo(berlinMorning.Add(time.Duration(m) * time.Minute))
		runScheduler(t, client)
	}
	if n := len(queued.Pushed[digest.Send]()); n != 1 {
		t.Errorf("the scheduler pushed %d jobs during the backoff, want only the first", n)
	}
	if _, _, attempts := sendRow(t, client, ana.ID); attempts != 3 {
		t.Errorf("%d attempts counted, want 3", attempts)
	}

	// The job is lost after its last attempt: 40 minutes later the sweep
	// queues another, which delivers the same email.
	provider.fail.Store(false)
	client.TravelTo(berlinMorning.Add(21*time.Minute + 41*time.Minute))
	runScheduler(t, client)
	if n := len(queued.Pushed[digest.Send]()); n != 2 {
		t.Fatalf("the sweep pushed %d jobs in all, want 2", n)
	}
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err != nil {
		t.Fatal(err)
	}
	attempts, delivered := provider.state()
	if delivered != 1 || len(attempts) != 4 || attempts[3] != attempts[0] {
		t.Errorf("deliveries %q, %d emails", attempts, delivered)
	}
	if status, _, _ := sendRow(t, client, ana.ID); status != "sent" {
		t.Errorf("status %s", status)
	}
}

// m4: an unsubscribe that lands while the job builds the digest wins: the
// claim reads the settings again under their lock.
func TestUnsubscribingWhileTheDigestIsBuiltStopsIt(t *testing.T) {
	client := tests.NewCommitting(t)
	emails := mailtest.New(client)
	exec(t, client.Context(), `truncate digest_settings, digest_sends`)
	r := newDigestReader(t, client, fmt.Sprintf("unsub_%d", stamp()))
	id := addStory(t, client, fixtureStory{Source: r.Sources[0], Title: "Tram", Facts: 80})
	exec(t, client.Context(), `update items set published_at = now() - interval '2 hours', ready_at = now() - interval '1 hour' where id = $1`, id)
	turnOn(t, client, r.ID, digest.Choice{})
	now := time.Now()
	day := core.DayOf(now, berlin())
	exec(t, client.Context(), `insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		values ($1, $2::date, $3, 'queued', now(), now())`, r.ID, day.String(), now.UTC())

	// The unsubscribe holds the settings' lock, its change not committed
	// yet, while the job reads the settings (still on) and builds.
	locked, release := make(chan struct{}), make(chan struct{})
	unsubscribed := make(chan error, 1)
	go func() {
		unsubscribed <- db.Transaction(client.Context(), func(ctx context.Context) error {
			if err := services.From(ctx).Store.LockDigest(ctx, r.ID); err != nil {
				return err
			}
			if _, err := db.Exec(ctx, `update digest_settings set enabled = false, next_digest_at = null, next_digest_day = null
				where user_id = $1`, r.ID); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	sent := make(chan error, 1)
	go func() { sent <- digest.SendAt(client.Context(), r.ID, day, now) }()
	// The job waits for the lock in its claim.
	deadline := time.Now().Add(30 * time.Second)
	for {
		var waiting int
		_ = db.From(client.Context()).QueryRowContext(client.Context(),
			`select count(*) from pg_locks where locktype = 'advisory' and not granted`).Scan(&waiting)
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the job never waited for the settings' lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	if err := errors.Join(<-unsubscribed, <-sent); err != nil {
		t.Fatal(err)
	}
	emails.AssertNothingSent()
	if status, reason, _ := sendRow(t, client, r.ID); status != "skipped" || reason != "off" {
		t.Errorf("%s %s", status, reason)
	}
}

// M3 / R1 / m5 / n1: what a story link records.
func TestStoryLinksCountReadersNotScanners(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(5)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	stories := digestEmails(emails)[0].Mailable.Stories
	paths := make([]string, len(stories))
	for i, s := range stories {
		paths[i] = storyLinkPath(t, s.URL)
	}

	// A HEAD (a link preview) redirects and records nothing; so does a
	// token with a line break in it, which is no token at all.
	client.TravelTo(berlinMorning.Add(time.Hour))
	client.NewBrowser().WithoutRedirects().Head(paths[0]).AssertFound()
	if n := digestOpens(t, client, ana.ID); n != 0 {
		t.Errorf("HEAD recorded %d opens", n)
	}
	token := strings.TrimPrefix(paths[0], "/d/")
	client.NewBrowser().Get("/d/" + token[:2] + "%0A" + token[2:]).AssertNotFound()

	// A reader opens one story: it counts, also right after another a few
	// seconds later.
	client.NewBrowser().WithoutRedirects().Get(paths[0]).AssertFound()
	client.TravelTo(berlinMorning.Add(time.Hour + 3*time.Second))
	client.NewBrowser().WithoutRedirects().Get(paths[1]).AssertFound()
	if n := digestOpens(t, client, ana.ID); n != 2 {
		t.Fatalf("a reader's two opens recorded %d", n)
	}

	// A scanner follows every link within a second: none of it counts, and
	// the first two it opened are taken back.
	client.TravelTo(berlinMorning.Add(2 * time.Hour))
	for i, path := range paths {
		client.TravelTo(berlinMorning.Add(2*time.Hour + time.Duration(i)*200*time.Millisecond))
		client.NewBrowser().WithoutRedirects().Get(path).AssertFound()
	}
	if n := digestOpens(t, client, ana.ID); n != 2 {
		t.Errorf("after a scanner's burst: %d opens, want the reader's 2", n)
	}

	// The account is gone: the old email's link still leads to the article.
	exec(t, client.Context(), `delete from users where id = $1`, ana.ID)
	client.TravelTo(berlinMorning.Add(3 * time.Hour))
	client.NewBrowser().WithoutRedirects().Get(paths[2]).AssertFound()
}

// m7: past its limit a story link still leads to the article; it only
// stops counting.
func TestAStoryLinkOverItsLimitStillRedirects(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(1)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	path := storyLinkPath(t, digestEmails(emails)[0].Mailable.Stories[0].URL)
	browser := client.NewBrowser().WithoutRedirects().WithIP("198.51.100.7")
	for i := range 125 {
		client.TravelTo(berlinMorning.Add(time.Hour + time.Duration(i)*3*time.Second/10))
		if res := browser.Get(path); res.Status != http.StatusFound {
			t.Fatalf("request %d: %d", i+1, res.Status)
		}
	}
}

// m7: one-click unsubscribes of many people can come from one provider's
// server; each code has its own limit.
func TestUnsubscribesAreLimitedPerCodeNotPerAddress(t *testing.T) {
	client := tests.New(t)
	keys := digest.Keys(client.Context())
	browser := client.NewBrowser().WithIP("203.0.113.9")
	for i := range 30 {
		u := person(t, client, fmt.Sprintf("reader%d", i))
		turnOn(t, client, u.ID, digest.Choice{})
		browser.Post("/digest/unsubscribe/"+keys.UnsubscribeCode(u.ID), nil).AssertOK()
	}
	code := keys.UnsubscribeCode(person(t, client, "repeat").ID)
	for i := range 10 {
		if res := browser.Post("/digest/unsubscribe/"+code, nil); res.Status != http.StatusOK {
			t.Fatalf("request %d of one code: %d", i+1, res.Status)
		}
	}
	browser.Post("/digest/unsubscribe/"+code, nil).AssertTooManyRequests()
}

// m1 / R5: stories the stream already showed (not opened) come after the
// unseen ones, as on the stream.
func TestTheDigestPutsWhatTheStreamShowedAfterTheUnseen(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	ids := readyStories(t, client, ana, manyStories(10)...)
	turnOn(t, client, ana.ID, digest.Choice{Stories: 5})
	// She scrolled past the top three last night.
	for _, id := range ids[:3] {
		exec(t, client.Context(), `insert into events (user_id, item_id, kind, at) values ($1, $2, 'impression', $3)`,
			ana.ID, id, berlinMorning.Add(-9*time.Hour).UTC())
	}
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	got := emailStoryTitles(digestEmails(emails)[0].Mailable)
	want := streamTitles(streamOf(t, client.ActingAs(&ana.User), "/stream?page=1"), 5)
	if !slices.Equal(got, want) {
		t.Errorf("digest %q\nstream %q", got, want)
	}
	if len(got) > 0 && slices.Contains([]string{"Story 00", "Story 01", "Story 02"}, got[0]) {
		t.Errorf("a story the stream showed leads the digest: %q", got)
	}
}

// n9: a cluster with a new item comes with the story the stream picks for
// it, an older one when the new one doesn't make it.
func TestTheDigestPicksEachClustersStoryAsTheStreamDoes(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	// Yesterday's strong story was in no digest; this morning a loud report
	// of the same event arrives, which the stream's limits hide.
	client.TravelTo(berlinMorning.Add(-2 * time.Hour))
	old := addStory(t, client, fixtureStory{Source: ana.Sources[0], Title: "Harbour ferry approved, full report", Facts: 95, Hype: 2})
	fresh := addStory(t, client, fixtureStory{Source: ana.Sources[1], Title: "FERRY!!! Council says yes", Facts: 10, Hype: 95})
	exec(t, client.Context(), `update items set published_at = $2, created_at = $2, ready_at = $2 where id = $1`,
		old, berlinMorning.Add(-26*time.Hour).UTC())
	exec(t, client.Context(), `update items set published_at = $2, created_at = $2, ready_at = $2, cluster_id = $3 where id = $1`,
		fresh, berlinMorning.Add(-2*time.Hour).UTC(), old)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	got := emailStoryTitles(digestEmails(emails)[0].Mailable)
	want := streamTitles(streamOf(t, client.ActingAs(&ana.User), "/stream?page=1"), 1)
	if !slices.Equal(got, want) || got[0] != "Harbour ferry approved, full report" {
		t.Errorf("digest %q, stream %q", got, want)
	}
}

// M3: an open from a digest's link counts half of one from the stream in
// the source's affinity; for read and Stats it is a whole open.
func TestADigestOpenCountsHalfForTheSource(t *testing.T) {
	client := tests.New(t)
	ana := newDigestReader(t, client, "ana")
	ids := readyStories(t, client, ana, fixtureStory{Source: ana.Sources[0], Title: "A"}, fixtureStory{Source: ana.Sources[0], Title: "B"},
		fixtureStory{Source: ana.Sources[0], Title: "C"})
	at := client.Now().UTC()
	exec(t, client.Context(), `insert into events (user_id, item_id, kind, at) values ($1, $2, 'open', $3)`, ana.ID, ids[0], at)
	exec(t, client.Context(), `insert into events (user_id, item_id, kind, at, meta) values ($1, $2, 'open', $3, '{"from":"digest"}')`, ana.ID, ids[1], at)
	exec(t, client.Context(), `insert into events (user_id, item_id, kind, at, meta) values ($1, $2, 'open', $3, '{"from":"digest"}')`, ana.ID, ids[2], at)
	affinities, err := services.From(client.Context()).Store.SourceAffinities(client.Context(), ana.ID, at.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if a := affinities[ana.Sources[0]]; a.Affinity != rank.Affinity(0, 2) || a.Opens != 2 {
		t.Errorf("affinity %+v, want that of 2 opens", a)
	}
	read, err := services.From(client.Context()).Store.ReadClusters(client.Context(), ana.ID, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(read) != 3 {
		t.Errorf("read %v, %v", read, err)
	}
}

// m3 / R6: saving Settings unchanged while today's digest is due, before
// the scheduler took it, keeps it.
func TestSavingSettingsWhileTheDigestIsDueKeepsIt(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(2 * time.Minute))
	form := settingsForm(ana.User)
	form["digest"] = map[string]any{"enabled": true, "time": "07:00", "weekdaysOnly": false, "stories": 7, "timezone": "Europe/Berlin"}
	client.ActingAs(&ana.User).PutJSON("/settings", form).AssertRedirect("/settings")
	client.TravelTo(berlinMorning.Add(3 * time.Minute))
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)
	if sends := digestSends(t, client, ana.ID); len(sends) != 1 || sends[0].Day.String() != "2026-12-10" {
		t.Errorf("sends %+v", sends)
	}

	// A changed time starts from now: the next 07:30 (tomorrow's; today
	// had its digest).
	form["digest"] = map[string]any{"enabled": true, "time": "07:30", "weekdaysOnly": false, "stories": 7, "timezone": "Europe/Berlin"}
	client.ActingAs(&ana.User).PutJSON("/settings", form).AssertRedirect("/settings")
	if s := digestSettings(t, client, ana.ID); !s.NextAt.Equal(berlinMorning.Add(24*time.Hour + 30*time.Minute)) {
		t.Errorf("next %v", s.NextAt)
	}
}

// m6: the commands that send or move the clock only run while developing.
func TestTheDigestCommandsRunOnlyLocallyAndInTests(t *testing.T) {
	for _, env := range []string{"staging", "production"} {
		t.Run(env, func(t *testing.T) {
			client := tests.New(t, laraveltest.Env(legalEnv), laraveltest.Env(map[string]string{"APP_ENV": env, "APP_URL": "https://example.com",
				"QUEUE_CONNECTION": "database", "EMAIL_HMAC_KEY": "a-key-of-its-own-for-the-email-hmacs"}))
			person(t, client, "ana")
			client.Command("digest:run").AssertFailed().AssertErrorOutputContains("only runs with APP_ENV=local or testing")
			client.Command("digest:preview ana").AssertFailed().AssertErrorOutputContains("only runs with APP_ENV=local or testing")
		})
	}
	t.Run("local", func(t *testing.T) {
		client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))
		person(t, client, "ana")
		client.Command("digest:run").AssertSuccessful()
		client.Command("digest:preview ana").AssertSuccessful()
	})
}

// n7: Turn on says the time and the timezone the digest runs in, that it
// is UTC when the browser sent none we know, and links to Settings.
func TestTurnOnSaysWhichTimezone(t *testing.T) {
	client := tests.New(t)
	link := map[string]any{"href": "/settings#digest", "label": "Change it in Settings"}
	ana := newDigestReader(t, client, "ana")
	client.ActingAs(&ana.User).Post("/digest/offer", url.Values{"turnOn": {"1"}, "timezone": {"America/New_York"}}).
		AssertFlash("toast", "The Digest is on, at 07:00 America/New York time.").AssertFlash("toastLink", link)
	ben := newDigestReader(t, client, "ben")
	client.ActingAs(&ben.User).Post("/digest/offer", url.Values{"turnOn": {"1"}, "timezone": {"Mars/Olympus"}}).
		AssertFlash("toast", "The Digest is on, at 07:00 UTC: your browser didn't tell us your timezone.").
		AssertFlash("toastLink", link)
	if s := digestSettings(t, client, ben.ID); s.Timezone != "UTC" {
		t.Errorf("timezone %q", s.Timezone)
	}
	cleo := newDigestReader(t, client, "cleo")
	client.ActingAs(&cleo.User).Post("/digest/offer", url.Values{"turnOn": {"0"}, "timezone": {"Europe/Berlin"}}).
		AssertFlashMissing("toast")
}

// The offer's own time select: Turn on saves the picked time, any half
// hour of the day, and refuses one that isn't on the list.
func TestTurnOnTakesThePickedTime(t *testing.T) {
	client := tests.New(t)
	ana := newDigestReader(t, client, "ana")
	as := client.ActingAs(&ana.User)
	as.Post("/digest/offer", url.Values{"turnOn": {"1"}, "time": {"18:15"}, "timezone": {"Europe/Berlin"}}).
		AssertInvalid("time")
	as.Post("/digest/offer", url.Values{"turnOn": {"1"}, "time": {"21:30"}, "timezone": {"Europe/Berlin"}}).
		AssertFlash("toast", "The Digest is on, at 21:30 Europe/Berlin time.")
	if s := digestSettings(t, client, ana.ID); !s.Enabled || s.Minute != 21*60+30 {
		t.Errorf("settings %+v", s)
	}
}

// n8: the unsubscribe page speaks the person's language.
func TestTheUnsubscribePageSpeaksThePersonsLanguage(t *testing.T) {
	client := tests.New(t)
	keys := digest.Keys(client.Context())
	ana := person(t, client, "ana", func(u *models.User) { u.Settings.V.SummaryLanguage = "de" })
	ben := person(t, client, "ben")
	client.NewBrowser().Get("/digest/unsubscribe/"+keys.UnsubscribeCode(ana.ID)).AssertOK().AssertProp("language", "de")
	client.NewBrowser().Get("/digest/unsubscribe/"+keys.UnsubscribeCode(ben.ID)).AssertOK().AssertProp("language", "en")
}
