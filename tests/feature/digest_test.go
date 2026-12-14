package feature_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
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
	"app/internal/store"
	"app/models"
	"app/services"
	"app/tests"
)

// digestReader is a person who follows sources with stories, the
// morning digest not asked about yet.
type digestReader struct {
	models.User
	Sources []int64
}

func newDigestReader(t *testing.T, client *laraveltest.Client, handle string, states ...func(*models.User)) digestReader {
	t.Helper()
	r := digestReader{User: person(t, client, handle, states...)}
	for _, title := range []string{"Stadtbote", "Kiezblatt", "Hafenpost"} {
		source := streamSource(t, client, handle+" "+title)
		follow(t, client, r.ID, source, "filter")
		r.Sources = append(r.Sources, source)
	}

	return r
}

// turnOn saves the digest on for the person, as Settings does.
func turnOn(t *testing.T, client *laraveltest.Client, userID int64, c digest.Choice) {
	t.Helper()
	c.Enabled = true
	if c.Minute == 0 {
		c.Minute = core.DefaultMinute
	}
	if c.Stories == 0 {
		c.Stories = core.DefaultStories
	}
	if c.Timezone == "" {
		c.Timezone = "Europe/Berlin"
	}
	if err := digest.Save(client.Context(), userID, c); err != nil {
		t.Fatal(err)
	}
}

func digestSettings(t *testing.T, client *laraveltest.Client, userID int64) store.DigestSettings {
	t.Helper()
	s, ok, err := services.From(client.Context()).Store.DigestSettings(client.Context(), userID)
	if err != nil || !ok {
		t.Fatalf("digest settings: %v, %v", ok, err)
	}

	return s
}

// dueNow moves the person's next digest to now, so the next scheduler run
// takes it.
func dueNow(t *testing.T, client *laraveltest.Client, userID int64) {
	t.Helper()
	exec(t, client.Context(), `update digest_settings set next_digest_at = $2 where user_id = $1`, userID, client.Now().UTC())
}

func runScheduler(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	if err := digest.QueueDue(client.Context()); err != nil {
		t.Fatal(err)
	}
}

func digestEmails(emails *mailtest.Fake) []mailtest.Email[digest.Email] {
	return emails.Sent[digest.Email]()
}

func digestSends(t *testing.T, client *laraveltest.Client, userID int64) []store.DigestSend {
	t.Helper()
	var sends []store.DigestSend
	rows, err := db.From(client.Context()).QueryContext(client.Context(),
		`select local_date::text, status, coalesce(reason, ''), due_at from digest_sends where user_id = $1 order by local_date`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s store.DigestSend
		var day string
		if err := rows.Scan(&day, &s.Status, &s.Reason, &s.DueAt); err != nil {
			t.Fatal(err)
		}
		s.Day, _ = core.ParseDay(day)
		s.DueAt = s.DueAt.UTC()
		sends = append(sends, s)
	}

	return sends
}

func storyLinkPath(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil || !strings.HasPrefix(u.Path, "/d/") {
		t.Fatalf("story link %q", link)
	}

	return u.Path
}

func emailStoryTitles(e digest.Email) []string {
	var titles []string
	for _, s := range e.Stories {
		titles = append(titles, s.Title)
	}

	return titles
}

func streamTitles(stories []streamStory, n int) []string {
	var titles []string
	for _, s := range stories[:min(n, len(stories))] {
		titles = append(titles, s.Title)
	}

	return titles
}

func TestTheDigestGoesOutOnlyToPeopleWhoTurnedItOn(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	addStory(t, client, fixtureStory{Source: ana.Sources[0], Title: "Tram line 4 extended", Facts: 80})
	client.TravelTo(client.Now().Add(24 * time.Hour))

	runScheduler(t, client)
	emails.AssertNothingSent()
	client.AssertDatabaseEmpty("digest_sends")

	// The stream offers it once; "No thanks" is an answer, and the card is gone.
	asAna := client.ActingAs(&ana.User)
	offered := asAna.Get("/stream").AssertOK().AssertProp("digestOffer", true)
	if times := offered.Prop[[]string]("digestTimes"); len(times) != 48 || times[0] != "00:00" {
		t.Errorf("the offer's times %q", times)
	}
	asAna.PostJSON("/digest/offer", map[string]any{"turnOn": false, "timezone": "Europe/Berlin"}).AssertRedirect("/stream")
	asAna.Get("/stream").AssertOK().AssertProp("digestOffer", false)
	if s := digestSettings(t, client, ana.ID); s.Enabled || s.NextAt != nil {
		t.Errorf("settings after No thanks: %+v", s)
	}
	runScheduler(t, client)
	emails.AssertNothingSent()
}

func TestTurningTheDigestOnFromTheStreamSendsItAtTheLocalMorning(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	// Wednesday 9 December 2026, 21:00 in Berlin.
	client.TravelTo(time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC))
	for i, title := range []string{"Tram line 4 extended", "Library opens on Sundays", "New bike lanes on Ring", "Market moves"} {
		addStory(t, client, fixtureStory{Source: ana.Sources[i%3], Title: title, Facts: 90 - i*5, Age: time.Duration(i+1) * time.Hour,
			Summaries: map[string]string{"en": "What happened with " + title}})
	}
	shiftStories(t, client, client.Now())

	asAna := client.ActingAs(&ana.User)
	asAna.Get("/stream").AssertOK().AssertProp("digestOffer", true)
	asAna.PostJSON("/digest/offer", map[string]any{"turnOn": true, "timezone": "Europe/Berlin"}).AssertRedirect("/stream")
	s := digestSettings(t, client, ana.ID)
	want := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC) // 07:00 in Berlin
	if !s.Enabled || s.Timezone != "Europe/Berlin" || s.Minute != 420 || s.Stories != 7 || s.NextAt == nil || !s.NextAt.Equal(want) {
		t.Fatalf("settings after Turn on: %+v", s)
	}

	client.TravelTo(want.Add(-time.Minute))
	runScheduler(t, client)
	emails.AssertNothingSent()

	client.TravelTo(want.Add(20 * time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 || !sent[0].HasTo("ana@example.com") {
		t.Fatalf("sent %d digests", len(sent))
	}
	email := sent[0]
	if email.Subject != "The Digest: "+email.Mailable.Stories[0].Title+" and 3 more" {
		t.Errorf("subject %q", email.Subject)
	}
	if email.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" ||
		!strings.Contains(email.Headers["List-Unsubscribe"], "/digest/unsubscribe/") {
		t.Errorf("headers %v", email.Headers)
	}
	stream := streamOf(t, asAna, "/stream")
	if got, want := emailStoryTitles(email.Mailable), streamTitles(stream, 4); !slices.Equal(got, want) {
		t.Errorf("digest order %q, stream order %q", got, want)
	}

	// Shown in the digest, not read: the stream still has them unread.
	client.AssertDatabaseCount("events", 4)
	for _, s := range stream {
		if s.Read {
			t.Errorf("%q is read after the digest", s.Title)
		}
	}
	sends := digestSends(t, client, ana.ID)
	if len(sends) != 1 || sends[0].Status != "sent" || sends[0].Day.String() != "2026-12-10" {
		t.Errorf("sends %+v", sends)
	}
	if s := digestSettings(t, client, ana.ID); !s.NextAt.Equal(want.Add(24 * time.Hour)) {
		t.Errorf("next %v", s.NextAt)
	}
	asAna.Get("/stream").AssertOK().AssertProp("digestOffer", false)
}

// shiftStories moves every story to have been published and made ready an
// hour before at.
func shiftStories(t *testing.T, client *laraveltest.Client, at time.Time) {
	t.Helper()
	exec(t, client.Context(), `
		update items set published_at = $1::timestamp - (now() - published_at), created_at = $1::timestamp - interval '1 hour',
			ready_at = $1::timestamp - interval '1 hour'`, at.UTC())
}

// berlinMorning is 07:00 in Berlin on 10 December 2026, a Thursday.
var berlinMorning = time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)

// readyStories adds stories to the reader's sources and makes them
// published and ready an hour before berlinMorning, with the clock on the
// evening before.
func readyStories(t *testing.T, client *laraveltest.Client, r digestReader, stories ...fixtureStory) []int64 {
	t.Helper()
	client.TravelTo(berlinMorning.Add(-10 * time.Hour))
	var ids []int64
	for i, s := range stories {
		if s.Source == 0 {
			s.Source = r.Sources[i%len(r.Sources)]
		}
		if s.Age == 0 {
			s.Age = time.Duration(i+1) * 10 * time.Minute
		}
		ids = append(ids, addStory(t, client, s))
	}
	exec(t, client.Context(), `
		update items set published_at = $1::timestamp - (now() - published_at), created_at = $1::timestamp - interval '1 hour',
			ready_at = $1::timestamp - interval '1 hour' where id = any($2)`, client.Now().UTC(), ids)

	return ids
}

func manyStories(n int) []fixtureStory {
	var stories []fixtureStory
	for i := range n {
		stories = append(stories, fixtureStory{Title: fmt.Sprintf("Story %02d", i), Facts: 95 - i*3, Hype: 5 + i*4, AI: 3,
			Summaries: map[string]string{"en": fmt.Sprintf("What happened in story %02d.", i)}})
	}

	return stories
}

func TestTheDigestHasTheStreamsOrderAcrossBlocksAndSources(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	// Most stories from one source, so the source mix reorders them.
	stories := manyStories(14)
	for i := range stories {
		if i%4 != 3 {
			stories[i].Source = ana.Sources[0]
		}
	}
	readyStories(t, client, ana, stories...)
	turnOn(t, client, ana.ID, digest.Choice{Stories: 10})

	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("sent %d digests", len(sent))
	}
	got := emailStoryTitles(sent[0].Mailable)
	want := streamTitles(streamOf(t, client.ActingAs(&ana.User), "/stream?page=1"), 10)
	if more := streamOf(t, client.ActingAs(&ana.User), "/stream?page=2"); len(want) < 10 {
		want = append(want, streamTitles(more, 10-len(want))...)
	}
	if !slices.Equal(got, want) {
		t.Errorf("digest order\n%q\nstream order\n%q", got, want)
	}
	if len(got) != 10 || sent[0].Subject != "The Digest: "+got[0]+" and 9 more" {
		t.Errorf("%d stories, subject %q", len(got), sent[0].Subject)
	}
}

func TestTheDigestKeepsTheRulesAndFiltersAndLeavesOutWhatWasReadOrSaved(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	bob := person(t, client, "bob")
	befriend(t, client, ana.User, bob)
	ids := readyStories(t, client, ana,
		fixtureStory{Title: "Tram line 4 extended", Facts: 90},
		fixtureStory{Title: "Casino opens downtown", Facts: 85},
		fixtureStory{Title: "Thin rumour about the mayor", Facts: 10},
		fixtureStory{Title: "Opened yesterday", Facts: 80},
		fixtureStory{Title: "Saved for later", Facts: 80},
		fixtureStory{Title: "Copy of the opened one", Facts: 80},
		fixtureStory{Title: "Library opens on Sundays", Facts: 70},
	)
	ctx := client.Context()
	exec(t, ctx, `update items set cluster_id = $1 where id = $2`, ids[3], ids[5])
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'No casinos', $2, true, now(), now())`, ana.ID,
		`{"version":1,"name":"No casinos","enabled":true,"when":{"topic":"casino"},"scope":{"sources":"any"},"action":{"type":"hide"}}`)
	exec(t, ctx, `insert into events (user_id, item_id, kind, at) values ($1, $2, 'open', $3)`, ana.ID, ids[3], client.Now().UTC())
	exec(t, ctx, `insert into saves (user_id, item_id, created_at) values ($1, $2, now())`, ana.ID, ids[4])
	turnOn(t, client, ana.ID, digest.Choice{Stories: 10})

	// Without a friend's recommendation, and with one: the list is the same.
	client.TravelTo(berlinMorning.Add(-time.Minute))
	before, err := digest.Build(client.Context(), &ana.User, 10, client.Now())
	if err != nil {
		t.Fatal(err)
	}
	recommend(t, client.ActingAs(&bob), recommendBody{ItemID: readableStory(t, client, bob, "Bob's pick"), Friends: []string{"ana"}})
	// A friend recommending one of ana's own candidates changes nothing either.
	exec(t, ctx, `insert into subscriptions (user_id, source_id, mode, topics, created_at, updated_at) values ($1, $2, 'filter', '{}', now(), now())`,
		bob.ID, ana.Sources[0])
	recommend(t, client.ActingAs(&bob), recommendBody{ItemID: ids[6], Friends: []string{"ana"}})
	after, err := digest.Build(client.Context(), &ana.User, 10, client.Now())
	if err != nil {
		t.Fatal(err)
	}
	titles := func(d digest.Digest) []string {
		var out []string
		for _, s := range d.Stories {
			out = append(out, s.Title)
		}
		return out
	}
	if !slices.Equal(titles(before), titles(after)) {
		t.Errorf("a friend's recommendation changed the list: %q, then %q", titles(before), titles(after))
	}
	if want := []string{"Tram line 4 extended", "Library opens on Sundays"}; !slices.Equal(titles(after), want) {
		t.Errorf("stories %q, want %q", titles(after), want)
	}

	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("sent %d digests", len(sent))
	}
	m := sent[0].Mailable
	if m.RecommendationCount != 2 || len(m.Recommendations) != 2 || m.Recommendations[0].From != "bob" {
		t.Errorf("recommendations %d %+v", m.RecommendationCount, m.Recommendations)
	}
	for _, want := range []string{"Recommended to you", "@bob: Library opens on Sundays", "@bob: Bob's pick", "/friends"} {
		if !strings.Contains(sent[0].Text, want) {
			t.Errorf("the text lacks %q", want)
		}
	}
}

func TestNothingNewSendsNoEmailAndSaysSo(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)

	// The next morning: nothing became ready since.
	client.TravelTo(berlinMorning.Add(24*time.Hour + time.Second))
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)
	sends := digestSends(t, client, ana.ID)
	if len(sends) != 2 || sends[1].Status != "skipped" || sends[1].Reason != "nothing_new" || sends[1].Day.String() != "2026-12-11" {
		t.Fatalf("sends %+v", sends)
	}

	// A story made ready after that skip goes out the morning after.
	client.TravelTo(berlinMorning.Add(30 * time.Hour))
	story := addStory(t, client, fixtureStory{Source: ana.Sources[0], Title: "Late news", Facts: 80})
	exec(t, client.Context(), `update items set published_at = $1, created_at = $1, ready_at = $1 where id = $2`, client.Now().UTC(), story)
	client.TravelTo(berlinMorning.Add(48*time.Hour + time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 2 || !slices.Equal(emailStoryTitles(sent[1].Mailable), []string{"Late news"}) || sent[1].Subject != "The Digest: Late news" {
		t.Errorf("the third morning: %d emails, %q", len(sent), emailStoryTitles(sent[len(sent)-1].Mailable))
	}
}

func TestARecommendationAloneStillSendsTheDigest(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	bob := person(t, client, "bob")
	befriend(t, client, ana.User, bob)
	readyStories(t, client, ana, manyStories(2)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)

	// No story became ready since, but bob recommended one.
	client.TravelTo(berlinMorning.Add(12 * time.Hour))
	recommend(t, client.ActingAs(&bob), recommendBody{ItemID: readableStory(t, client, bob, "Bob's pick"), Friends: []string{"ana"}})
	client.TravelTo(berlinMorning.Add(24*time.Hour + time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 2 {
		t.Fatalf("sent %d digests", len(sent))
	}
	m := sent[1]
	if len(m.Mailable.Stories) != 0 || m.Subject != "The Digest: 1 new recommendation from a friend" {
		t.Errorf("stories %q, subject %q", emailStoryTitles(m.Mailable), m.Subject)
	}
	for _, want := range []string{"No new stories from your sources since your last digest.", "@bob: Bob"} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("the email lacks %q", want)
		}
	}
	if sends := digestSends(t, client, ana.ID); len(sends) != 2 || sends[1].Status != "sent" {
		t.Errorf("sends %+v", sends)
	}
}

func TestTheDigestGoesOutOnceWhateverRunsTwice(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})

	// Two scheduler runs in the same minute, even with the next digest
	// moved back by hand: one digest of the day.
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	runScheduler(t, client)
	dueNow(t, client, ana.ID)
	exec(t, client.Context(), `update digest_settings set next_digest_day = '2026-12-10' where user_id = $1`, ana.ID)
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)

	// The job again after it sent (a retry, a duplicate): nothing.
	day, _ := core.ParseDay("2026-12-10")
	if err := (digest.Send{UserID: ana.ID, Day: day.String()}).Handle(client.Context()); err != nil {
		t.Fatal(err)
	}
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err != nil {
		t.Fatal(err)
	}
	emails.AssertSentTimes[digest.Email](1)
	client.AssertDatabaseCount("digest_sends", 1)
	client.AssertDatabaseCount("events", 3)
}

func TestADigestMoreThanThreeHoursLateIsSkipped(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})

	// The scheduler was down until 10:01 in Berlin.
	client.TravelTo(berlinMorning.Add(3*time.Hour + time.Minute))
	runScheduler(t, client)
	emails.AssertNothingSent()
	sends := digestSends(t, client, ana.ID)
	if len(sends) != 1 || sends[0].Status != "skipped" || sends[0].Reason != "late" || !sends[0].DueAt.Equal(berlinMorning) {
		t.Fatalf("sends %+v", sends)
	}
	if s := digestSettings(t, client, ana.ID); !s.NextAt.Equal(berlinMorning.Add(24 * time.Hour)) {
		t.Errorf("next %v", s.NextAt)
	}

	// Within three hours it still goes out.
	story := addStory(t, client, fixtureStory{Source: ana.Sources[0], Title: "Fresh news", Facts: 80})
	exec(t, client.Context(), `update items set published_at = $1, created_at = $1, ready_at = $1 where id = $2`,
		berlinMorning.Add(20*time.Hour).UTC(), story)
	client.TravelTo(berlinMorning.Add(24*time.Hour + 2*time.Hour + 59*time.Minute))
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)
}

func TestTheDigestFollowsTheLocalMorningAcrossDaylightSaving(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	client.TravelTo(time.Date(2027, 3, 26, 12, 0, 0, 0, time.UTC))
	turnOn(t, client, ana.ID, digest.Choice{Minute: 7*60 + 30, Timezone: "Europe/Berlin"})
	ny := newDigestReader(t, client, "nyreader")
	turnOn(t, client, ny.ID, digest.Choice{Minute: 6 * 60, Timezone: "America/New_York", WeekdaysOnly: true})

	story := func(r digestReader, title string) {
		id := addStory(t, client, fixtureStory{Source: r.Sources[0], Title: title, Facts: 80})
		exec(t, client.Context(), `update items set published_at = $1, created_at = $1, ready_at = $1 where id = $2`,
			client.Now().Add(-time.Hour).UTC(), id)
	}
	// Each due moment in UTC: Berlin moves to summer time on Sunday 28
	// March 2027, New York on Sunday 14 March (already), so here only
	// Berlin's offset changes; New York skips the weekend.
	for _, at := range []time.Time{
		time.Date(2027, 3, 27, 6, 30, 0, 0, time.UTC), // Saturday, 07:30 CET
		time.Date(2027, 3, 28, 5, 30, 0, 0, time.UTC), // Sunday, 07:30 CEST
		time.Date(2027, 3, 29, 5, 30, 0, 0, time.UTC), // Monday, 07:30 CEST
		time.Date(2027, 3, 29, 10, 0, 0, 0, time.UTC), // Monday, 06:00 EDT
	} {
		client.TravelTo(at.Add(-2 * time.Hour))
		story(ana, "Berlin news for "+at.Format("Jan 2 15:04"))
		story(ny, "New York news for "+at.Format("Jan 2 15:04"))
		client.TravelTo(at.Add(-time.Minute))
		runScheduler(t, client)
		before := len(digestEmails(emails))
		client.TravelTo(at.Add(10 * time.Second))
		runScheduler(t, client)
		if got := len(digestEmails(emails)); got != before+1 {
			t.Errorf("at %s: %d emails, want %d", at, got, before+1)
		}
	}
	var days []string
	for _, s := range digestSends(t, client, ana.ID) {
		days = append(days, s.Day.String()+" "+s.DueAt.Format("15:04"))
	}
	if want := []string{"2027-03-27 06:30", "2027-03-28 05:30", "2027-03-29 05:30"}; !slices.Equal(days, want) {
		t.Errorf("Berlin sends %q, want %q", days, want)
	}
	days = nil
	for _, s := range digestSends(t, client, ny.ID) {
		days = append(days, s.Day.String()+" "+s.DueAt.Format("15:04")+" "+s.Status)
	}
	if want := []string{"2027-03-29 10:00 sent"}; !slices.Equal(days, want) {
		t.Errorf("New York sends %q, want %q", days, want)
	}
}

func TestDigestRunSendsOnceAtTheGivenTime(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(3)...)
	turnOn(t, client, ana.ID, digest.Choice{})

	// The app clock stays ten hours earlier: the digest queued at --at is
	// not taken for one whose job got lost and queued a second time. The
	// command sends in its own process; the queue keeps the job unrun.
	queued := queuetest.New(client, queuetest.Only(digest.Send{}))
	result := client.Command("digest:run --at=" + berlinMorning.Add(30*time.Second).Format(time.RFC3339)).AssertSuccessful()
	if got := strings.Count(result.Stderr, "2026-12-10 (due 2026-12-10T06:00:00Z): sent"); got != 1 {
		t.Errorf("sent %d times in the output:\n%s", got, result.Stderr)
	}
	queued.AssertPushedTimes[digest.Send](1)
	emails.AssertSentTimes[digest.Email](1)
	if s := digestSettings(t, client, ana.ID); !s.NextAt.Equal(berlinMorning.Add(24 * time.Hour)) {
		t.Errorf("next %v", s.NextAt)
	}
}

func TestStoryLinksRecordTheOpenOnlyWhenSignedAndInTime(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	bob := person(t, client, "bob")
	ids := readyStories(t, client, ana, manyStories(2)...)
	exec(t, client.Context(), `update items set url = 'https://news.example/story-' || id where id = any($1)`, ids)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("sent %d", len(sent))
	}
	first := sent[0].Mailable.Stories[0]
	path := storyLinkPath(t, first.URL)
	if !strings.Contains(sent[0].HTML, path) || !strings.Contains(sent[0].Text, path) {
		t.Error("the link isn't in both parts")
	}
	parsed, ok := digest.Keys(client.Context()).ParseToken(strings.TrimPrefix(path, "/d/"))
	if !ok || parsed.UserID != ana.ID {
		t.Fatalf("token %+v", parsed)
	}
	article := fmt.Sprintf("https://news.example/story-%d", parsed.ItemID)
	opens := func() int {
		var n int
		_ = db.From(client.Context()).QueryRowContext(client.Context(),
			`select count(*) from events where kind = 'open' and user_id = $1 and meta ->> 'from' = 'digest'`, ana.ID).Scan(&n)
		return n
	}

	// Signed out, from the mail client: recorded, and on to the article.
	client.NewBrowser().Get(path).AssertRedirect(article)
	if opens() != 1 {
		t.Fatalf("%d opens recorded", opens())
	}
	// Signed in as someone else: on to the article, nothing recorded.
	client.ActingAs(&bob).Get(path).AssertRedirect(article)
	if opens() != 1 {
		t.Errorf("someone else's click recorded: %d opens", opens())
	}
	// Signed in as ana: recorded, and the story is read in her stream.
	client.ActingAs(&ana.User).Get(path).AssertRedirect(article)
	if opens() != 2 {
		t.Errorf("%d opens", opens())
	}

	// A forged or tampered link finds nothing.
	client.NewBrowser().Get("/d/AQHq6bLZBg.LA9Vk_JzGiyMykYMIZQ77g").AssertNotFound()
	token := strings.TrimPrefix(path, "/d/")
	client.NewBrowser().Get("/d/" + token[:len(token)-2] + "AA").AssertNotFound()
	// Another person's story id under ana's signature: refused too.
	forged := digest.Keys(client.Context()).Token(core.Link{UserID: ana.ID, ItemID: ids[1], Expires: client.Now().Add(time.Hour)})
	if strings.Split(forged, ".")[1] == strings.Split(token, ".")[1] {
		t.Error("two links share a signature")
	}
	if opens() != 2 {
		t.Errorf("a bad link recorded: %d opens", opens())
	}

	// After 14 days: still the article, nothing recorded.
	client.TravelTo(berlinMorning.Add(core.LinkLifetime + time.Hour))
	client.NewBrowser().Get(path).AssertRedirect(article)
	if opens() != 2 {
		t.Errorf("an expired link recorded: %d opens", opens())
	}
}

func TestUnsubscribingTakesThePostNotTheLink(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(2)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("sent %d", len(sent))
	}
	header := sent[0].Headers["List-Unsubscribe"]
	if sent[0].Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || !strings.HasPrefix(header, "<http") {
		t.Fatalf("headers %v", sent[0].Headers)
	}
	link, _ := url.Parse(strings.Trim(header, "<>"))
	if !strings.Contains(sent[0].HTML, link.Path) || !strings.Contains(sent[0].Text, link.Path) {
		t.Error("the footer lacks the unsubscribe link")
	}
	for _, want := range []string{"You turned on The Digest", "/settings#digest"} {
		if !strings.Contains(strings.ToLower(sent[0].Text), strings.ToLower(want)) && !strings.Contains(sent[0].Text, want) {
			t.Errorf("the footer lacks %q", want)
		}
	}

	// Opening the link (a scanner, a preview) changes nothing.
	client.NewBrowser().Get(link.Path).AssertOK().AssertInertia("DigestUnsubscribes/Show").AssertProp("done", false)
	client.NewBrowser().Head(link.Path).AssertOK()
	if !digestSettings(t, client, ana.ID).Enabled {
		t.Fatal("GET turned it off")
	}
	// A forged code finds nothing.
	client.NewBrowser().PostBody("/digest/unsubscribe/AQ.AAAAAAAAAAAAAAAAAAAAAA", "application/x-www-form-urlencoded",
		[]byte("List-Unsubscribe=One-Click")).AssertNotFound()
	// The mail client's one-click POST, without a session or CSRF token.
	client.NewBrowser().PostBody(link.Path, "application/x-www-form-urlencoded", []byte("List-Unsubscribe=One-Click")).AssertOK()
	if s := digestSettings(t, client, ana.ID); s.Enabled || s.NextAt != nil {
		t.Errorf("after unsubscribing: %+v", s)
	}
	client.TravelTo(berlinMorning.Add(24*time.Hour + time.Second))
	runScheduler(t, client)
	emails.AssertSentTimes[digest.Email](1)
}

func TestTheEmailEscapesAndSpeaksGerman(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana", func(u *models.User) { u.Settings.V.SummaryLanguage = "de" })
	readyStories(t, client, ana,
		fixtureStory{Title: `Rathaus <script>alert("x")</script> & Co`, Facts: 90, Language: "de",
			Summaries: map[string]string{"de": "Was passiert ist: <b>fett</b> & mehr."}},
		fixtureStory{Title: "Ohne Bewertung", Unscored: true, Language: "de", Feed: "Der Anfang des Artikels."},
		fixtureStory{Title: "Ferry approved", Facts: 80, Summaries: map[string]string{"en": "The council approved the ferry."}},
	)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("sent %d", len(sent))
	}
	e := sent[0]
	if !strings.HasPrefix(e.Subject, "Der Digest: ") || !strings.HasSuffix(e.Subject, " und 2 weitere") {
		t.Errorf("subject %q", e.Subject)
	}
	if strings.Contains(e.HTML, "<script>") || strings.Contains(e.HTML, "<b>fett") ||
		!strings.Contains(e.HTML, "&lt;script&gt;") || !strings.Contains(e.HTML, "&amp; Co") {
		t.Error("the HTML part doesn't escape titles and summaries")
	}
	for _, want := range []string{`Rathaus <script>alert("x")</script> & Co`, "Was passiert ist: <b>fett</b> & mehr.", "Fakten 90",
		"Fakten nicht bewertet", "Der Anfang des Artikels.", "Warum?", "Donnerstag, 10. Dezember", "den Digest eingeschaltet", "Abbestellen"} {
		if !strings.Contains(e.Text, want) {
			t.Errorf("the text part lacks %q:\n%s", want, e.Text)
		}
	}
	// The English story's title and summary are marked English in the German email.
	if n := strings.Count(e.HTML, `lang="en"`); n != 2 {
		t.Errorf("%d parts marked English, want the English story's title and summary", n)
	}
	for _, want := range []string{`lang="de"`, "The council approved the ferry.", "prefers-color-scheme: dark", "max-width:600px", "Fakten nicht bewertet"} {
		if !strings.Contains(e.HTML, want) {
			t.Errorf("the HTML part lacks %q", want)
		}
	}
	for _, unwanted := range []string{"<img", "@font-face", "fonts.googleapis"} {
		if strings.Contains(e.HTML, unwanted) {
			t.Errorf("the HTML part has %q", unwanted)
		}
	}
}

func TestWhyLinesFollowTheShowWhySetting(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana", func(u *models.User) { u.Settings.V.HideWhyOnSmallTiles = true })
	readyStories(t, client, ana, manyStories(2)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	runScheduler(t, client)
	sent := digestEmails(emails)
	if len(sent) != 1 || strings.Contains(sent[0].Text, "Why?") || sent[0].Mailable.Stories[0].Why != "" {
		t.Errorf("Why? lines with Show Why? off")
	}
}

func TestADigestTurnedOffAfterItWasQueuedIsNotSent(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(2)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	// Queued, then turned off before the worker got to it.
	exec(t, client.Context(), `insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		values ($1, '2026-12-10', $2, 'queued', now(), now())`, ana.ID, berlinMorning)
	if err := digest.Unsubscribe(client.Context(), ana.ID); err != nil {
		t.Fatal(err)
	}
	day, _ := core.ParseDay("2026-12-10")
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err != nil {
		t.Fatal(err)
	}
	emails.AssertNothingSent()
	if sends := digestSends(t, client, ana.ID); sends[0].Status != "skipped" || sends[0].Reason != "off" {
		t.Errorf("sends %+v", sends)
	}
}

func TestSettingsSaveTheDigestAndSayWhenTheNextComes(t *testing.T) {
	client := tests.New(t)
	ana := newDigestReader(t, client, "ana")
	client.TravelTo(time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)) // Friday, 09:00 in New York
	asAna := client.ActingAs(&ana.User)
	page := asAna.Get("/settings").AssertOK()
	view := page.Prop[map[string]any]("digest")
	if view["asked"] != false || view["enabled"] != false || view["time"] != "07:00" || view["stories"] != float64(7) {
		t.Errorf("digest before any answer: %v", view)
	}
	if times := page.Prop[[]string]("digestTimes"); len(times) != 48 || times[0] != "00:00" || times[47] != "23:30" {
		t.Errorf("times %q", times)
	}

	form := settingsForm(ana.User)
	// Left off before anyone asked, the section is no answer.
	form["digest"] = map[string]any{"enabled": false, "time": "07:00", "weekdaysOnly": false, "stories": 7, "timezone": ""}
	asAna.PutJSON("/settings", form).AssertRedirect("/settings")
	client.AssertDatabaseEmpty("digest_sends")
	if _, asked, _ := digest.Current(client.Context(), ana.ID); asked {
		t.Error("an untouched section answered the offer")
	}

	for _, bad := range []map[string]any{
		{"enabled": true, "time": "24:00", "weekdaysOnly": false, "stories": 7, "timezone": "Europe/Berlin"},
		{"enabled": true, "time": "07:15", "weekdaysOnly": false, "stories": 7, "timezone": "Europe/Berlin"},
		{"enabled": true, "time": "07:00", "weekdaysOnly": false, "stories": 6, "timezone": "Europe/Berlin"},
		{"enabled": true, "time": "07:00", "weekdaysOnly": false, "stories": 7, "timezone": "Mars/Olympus"},
		{"enabled": true, "time": "07:00", "weekdaysOnly": false, "stories": 7, "timezone": "Local"},
	} {
		form["digest"] = bad
		asAna.PutJSON("/settings", form).AssertUnprocessable()
	}

	form["digest"] = map[string]any{"enabled": true, "time": "08:30", "weekdaysOnly": true, "stories": 10, "timezone": "America/New_York"}
	asAna.PutJSON("/settings", form).AssertRedirect("/settings")
	s := digestSettings(t, client, ana.ID)
	// Weekdays only, on a Friday after 08:30 there: Monday 14 December, 08:30 EST.
	if !s.Enabled || s.Minute != 510 || !s.WeekdaysOnly || s.Stories != 10 || s.Timezone != "America/New_York" ||
		!s.NextAt.Equal(time.Date(2026, 12, 14, 13, 30, 0, 0, time.UTC)) {
		t.Errorf("saved %+v, next %v", s, s.NextAt)
	}
	view = asAna.Get("/settings").AssertOK().Prop[map[string]any]("digest")
	if view["next"] != "Monday at 08:30" || view["timezone"] != "America/New_York" || view["asked"] != true {
		t.Errorf("digest view %v", view)
	}
	// Saving the rest of Settings without the section leaves it alone.
	delete(form, "digest")
	asAna.PutJSON("/settings", form).AssertRedirect("/settings")
	if !digestSettings(t, client, ana.ID).Enabled {
		t.Error("saving Settings without the section turned it off")
	}
}

func TestSuppressionTurnsTheDigestOffUntilTurnedOnAgain(t *testing.T) {
	client := tests.New(t)
	ana := newDigestReader(t, client, "ana")
	turnOn(t, client, ana.ID, digest.Choice{})
	if err := digest.SuppressFor(client.Context(), ana.ID, "bounce"); err != nil {
		t.Fatal(err)
	}
	if s := digestSettings(t, client, ana.ID); s.Enabled || s.NextAt != nil || s.SuppressedReason != "bounce" {
		t.Errorf("after a bounce: %+v", s)
	}
	view := client.ActingAs(&ana.User).Get("/settings").AssertOK().Prop[map[string]any]("digest")
	if view["suppressed"] != "bounce" || view["enabled"] != false {
		t.Errorf("view %v", view)
	}
	turnOn(t, client, ana.ID, digest.Choice{})
	if s := digestSettings(t, client, ana.ID); !s.Enabled || s.SuppressedReason != "" {
		t.Errorf("turned on again: %+v", s)
	}
}

// failingMail is a mail transport that refuses every email while failing
// is set, quoting the address as providers do, and records the rest.
type failingMail struct {
	failing atomic.Bool
	sent    atomic.Int32
}

func (f *failingMail) Send(_ context.Context, email *mail.Email) error {
	if f.failing.Load() {
		// Providers quote the address, in any case.
		return fmt.Errorf("550 mailbox unavailable: %s (<%s>)", email.To[0].Email, strings.ToUpper(email.To[0].Email))
	}
	f.sent.Add(1)

	return nil
}

func TestAMailerErrorIsRetriedWithinTheWindowThenRecorded(t *testing.T) {
	transport := &failingMail{}
	transport.failing.Store(true)
	client := tests.NewWith(t, func(o *laravel.Options) {
		register := o.Register
		o.Register = func(app *laravel.Registrar) error {
			if err := register(app); err != nil {
				return err
			}
			app.Mailer("failing", transport)
			return nil
		}
	}, laraveltest.Env(map[string]string{"MAIL_MAILER": "failing"}))
	ana := newDigestReader(t, client, "ana")
	readyStories(t, client, ana, manyStories(2)...)
	turnOn(t, client, ana.ID, digest.Choice{})
	client.TravelTo(berlinMorning.Add(time.Second))
	day, _ := core.ParseDay("2026-12-10")
	// The scheduler queues the job; this test plays the worker's attempts.
	queued := queuetest.New(client, queuetest.Only(digest.Send{}))
	runScheduler(t, client)
	queued.AssertPushedTimes[digest.Send](1)
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err == nil {
		t.Error("a refused send returned no error")
	}

	row := func() (status, reason, message string, attempts int) {
		_ = db.From(client.Context()).QueryRowContext(client.Context(), `
			select status, coalesce(reason, ''), coalesce(error, ''), attempts from digest_sends where user_id = $1`, ana.ID).
			Scan(&status, &reason, &message, &attempts)
		return
	}
	status, _, message, attempts := row()
	if status != "sending" || attempts != 1 || strings.Contains(strings.ToLower(message), "ana@example.com") || !strings.Contains(message, "[address]") {
		t.Fatalf("after a refused send: %s, %d attempts, %q", status, attempts, message)
	}
	// The impressions came with the claim; the email waits in the outbox.
	client.AssertDatabaseCount("events", 2)

	// The provider is back within the window: one email.
	transport.failing.Store(false)
	client.TravelTo(berlinMorning.Add(time.Hour))
	if err := digest.SendAt(client.Context(), ana.ID, day, client.Now()); err != nil {
		t.Fatal(err)
	}
	if status, _, _, _ := row(); status != "sent" || transport.sent.Load() != 1 {
		t.Errorf("after the retry: %s, %d sent", status, transport.sent.Load())
	}

	// Another morning: refused until the window closes, then failed.
	transport.failing.Store(true)
	exec(t, client.Context(), `delete from digest_sends`)
	exec(t, client.Context(), `insert into digest_sends (user_id, local_date, due_at, status, created_at, updated_at)
		values ($1, '2026-12-11', $2, 'queued', now(), now())`, ana.ID, berlinMorning.Add(24*time.Hour))
	next, _ := core.ParseDay("2026-12-11")
	story := addStory(t, client, fixtureStory{Source: ana.Sources[0], Title: "More news", Facts: 80})
	exec(t, client.Context(), `update items set published_at = $1, created_at = $1, ready_at = $1 where id = $2`,
		berlinMorning.Add(20*time.Hour).UTC(), story)
	client.TravelTo(berlinMorning.Add(24*time.Hour + time.Minute))
	if err := digest.SendAt(client.Context(), ana.ID, next, client.Now()); err == nil {
		t.Error("a refused send returned no error")
	}
	client.TravelTo(berlinMorning.Add(27*time.Hour + time.Minute))
	if err := digest.SendAt(client.Context(), ana.ID, next, client.Now()); err != nil {
		t.Fatal(err)
	}
	if status, reason, _, attempts := row(); status != "failed" || reason != "mailer" || attempts != 1 {
		t.Errorf("after the window: %s %s, %d attempts", status, reason, attempts)
	}
	// The failed digest's impressions are gone: those stories never
	// reached her, so the next digest may bring them.
	var impressions int
	_ = db.From(client.Context()).QueryRowContext(client.Context(), `select count(*) from events where at > $1`,
		berlinMorning.Add(23*time.Hour).UTC()).Scan(&impressions)
	if impressions != 0 || transport.sent.Load() != 1 {
		t.Errorf("after the failure: %d impressions, %d sent", impressions, transport.sent.Load())
	}
	// The job's Failed hook records the same for a job out of retries: a
	// delivery the mailer refused, or a digest that never got built.
	exec(t, client.Context(), `update digest_sends set status = 'sending', reason = null`)
	if err := (digest.Send{UserID: ana.ID, Day: next.String()}).Failed(client.Context(), errors.New("out of retries")); err != nil {
		t.Fatal(err)
	}
	if status, reason, _, _ := row(); status != "failed" || reason != "mailer" {
		t.Errorf("after Failed: %s %s", status, reason)
	}
	exec(t, client.Context(), `update digest_sends set status = 'queued', reason = null`)
	if err := (digest.Send{UserID: ana.ID, Day: next.String()}).Failed(client.Context(), errors.New("out of retries")); err != nil {
		t.Fatal(err)
	}
	if status, reason, _, _ := row(); status != "failed" || reason != "error" {
		t.Errorf("after Failed while queued: %s %s", status, reason)
	}
}

func TestTheDigestPreviewShowsTheEmailWhileDeveloping(t *testing.T) {
	t.Run("local", func(t *testing.T) {
		client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))
		ana := newDigestReader(t, client, "ana")
		readyStories(t, client, ana, fixtureStory{Title: "Tram line 4 extended", Facts: 90})
		client.TravelTo(berlinMorning)
		as := client.ActingAs(&ana.User)
		as.Get("/dev/mail/digest").AssertOK().AssertSee("Tram line 4 extended").AssertSee("The Digest")
		as.Get("/dev/mail/digest?format=text&language=de").AssertOK().
			AssertSee("Subject: Der Digest: Tram line 4 extended").AssertSee("Abbestellen")
		// A preview records nothing.
		if sends := digestSends(t, client, ana.ID); len(sends) != 0 {
			t.Errorf("sends %+v", sends)
		}
	})
	t.Run("not local", func(t *testing.T) {
		client := tests.New(t)
		ana := newDigestReader(t, client, "ana")
		client.ActingAs(&ana.User).Get("/dev/mail/digest").AssertNotFound()
	})
}
