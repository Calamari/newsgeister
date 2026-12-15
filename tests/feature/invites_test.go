package feature_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/queuetest"

	"app/accounts"
	"app/internal/domain"
	"app/models"
	"app/services"
	"app/social"
	"app/tests"
)

func emailHMAC(t *testing.T, client *laraveltest.Client, address string) []byte {
	t.Helper()

	return domain.EmailHMAC(services.From(client.Context()).Social.EmailKey, address)
}

func inviteEmails(emails *mailtest.Fake) []mailtest.Email[social.InviteEmail] {
	return emails.Sent[social.InviteEmail]()
}

func TestAnInviteByEmailSendsOneEmailWithItsOptOut(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	mara := person(t, client, "mara", func(u *models.User) { u.Settings.V.SummaryLanguage = "de" })
	story := readableStory(t, client, mara, "Bibliothek wird Reparaturcafé")
	asMara := client.ActingAs(&mara)

	rec := recommend(t, asMara, recommendBody{ItemID: story, Emails: []string{" New.Person@Example.org "}, Note: "Lies das!"})
	if rec.Message != "Recommended. It's on your public page." {
		t.Errorf("message %q", rec.Message)
	}

	sent := inviteEmails(emails)
	if len(sent) != 1 || !sent[0].HasTo("new.person@example.org") {
		t.Fatalf("sent %d invite emails", len(sent))
	}
	email := sent[0]
	if email.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" ||
		!strings.HasPrefix(email.Headers["List-Unsubscribe"], "<http") || !strings.Contains(email.Headers["List-Unsubscribe"], "/opt-out/") {
		t.Errorf("headers %v", email.Headers)
	}
	for _, want := range []string{"@mara", "Bibliothek wird Reparaturcafé", "Lies das!", "/invites/", "/opt-out/", "NewsGeister ist"} {
		if !strings.Contains(email.Text, want) || !strings.Contains(email.HTML, want) {
			t.Errorf("the email lacks %q:\n%s", want, email.Text)
		}
	}
	if !strings.Contains(email.Subject, "empfiehlt") {
		t.Errorf("subject %q is not German", email.Subject)
	}
	assertFooterIn(t, email.HTML, "Datenschutz", "Privacy")

	mac := emailHMAC(t, client, "new.person@example.org")
	client.AssertDatabaseHas("invites", db.Values{"inviter_id": mara.ID, "email_hmac": mac, "recommendation_id": rec.ID})
	client.AssertDatabaseHas("invite_sends", db.Values{"inviter_id": mara.ID, "email_hmac": mac})

	// The opt-out: opening the link changes nothing, the button (or a mail
	// client's one-click POST, without a session or CSRF token) does.
	optOut, _ := url.Parse(strings.Trim(email.Headers["List-Unsubscribe"], "<>"))
	client.Get(optOut.Path).AssertOK().AssertInertia("OptOuts/Show").AssertProp("done", false)
	client.Head(optOut.Path).AssertOK()
	client.AssertDatabaseEmpty("email_suppressions")
	client.NewBrowser().PostBody(optOut.Path, "application/x-www-form-urlencoded", []byte("List-Unsubscribe=One-Click")).AssertOK()
	client.AssertDatabaseHas("email_suppressions", db.Values{"email_hmac": mac})
	// A changed signature: one of its characters swapped for another. Not
	// the last, whose low bits base64 ignores, and never for itself.
	i := len(optOut.Path) - 5
	swap := map[bool]string{true: "B", false: "A"}[optOut.Path[i] == 'A']
	client.Get(optOut.Path[:i] + swap + optOut.Path[i+1:]).AssertNotFound()

	// Nobody can send to the address again.
	lea := person(t, client, "lea")
	recommend(t, client.ActingAs(&lea), recommendBody{ItemID: readableStory(t, client, lea, "Other"), Emails: []string{"new.person@example.org"}})
	if n := len(inviteEmails(emails)); n != 1 {
		t.Errorf("%d emails after the opt-out", n)
	}
}

func TestAnInviteEmailIsInEnglishByDefault(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	mara := person(t, client, "mara")
	client.ActingAs(&mara).PostJSON("/recommendations", recommendBody{Emails: []string{"someone@example.org"}}).
		AssertOK().AssertJSONPath("message", "Invite sent.")
	sent := inviteEmails(emails)
	if len(sent) != 1 || sent[0].Subject != "@mara invites you to NewsGeister" {
		t.Fatalf("sent %+v", sent)
	}
	if !strings.Contains(sent[0].Text, "Stop emails to this address") {
		t.Error("no opt-out in the email")
	}
	assertFooterIn(t, sent[0].HTML, "Privacy", "Datenschutz")
}

// The footer's legal links are in the email's language only.
func assertFooterIn(t *testing.T, html, want, other string) {
	t.Helper()
	if !strings.Contains(html, ">"+want+"</a>") || strings.Contains(html, other) {
		t.Errorf("the footer doesn't link %q alone:\n%s", want, html)
	}
}

type probe struct {
	address string
	status  int
	body    string
	headers []string
	jobs    int
	sql     []string
}

// The sender can't tell an unknown address from one with an account, one
// that opted out, or one of someone who blocked them: the same answer, the
// same headers, one queued job each, and the same queries. Everything that
// differs happens later, in the job.
func TestTheSenderCantTellWhatBecameOfAnAddress(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	record := laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.QueryListener = func(_ context.Context, q db.ExecutedQuery) {
			mu.Lock()
			queries = append(queries, q.SQL)
			mu.Unlock()
		}
	})
	client := tests.New(t, record)
	emails := mailtest.New(client)
	jobs := queuetest.New(client, queuetest.Only(social.DeliverInvite{}))

	mara := person(t, client, "mara")
	person(t, client, "jonas") // jonas@example.com has an account
	lea := person(t, client, "lea")
	client.ActingAs(&lea).PostJSON("/blocks", map[string]any{"handle": "mara"})
	exec(t, client.Context(), `insert into email_suppressions (email_hmac, created_at) values ($1, now())`,
		emailHMAC(t, client, "gone@example.org"))
	asMara := client.ActingAs(&mara)

	var probes []probe
	for _, address := range []string{"unknown@example.org", "jonas@example.com", "gone@example.org", "lea@example.com"} {
		before := len(jobs.Pushed[social.DeliverInvite]())
		mu.Lock()
		queries = nil
		mu.Unlock()
		res := asMara.PostJSON("/recommendations", recommendBody{Emails: []string{address}})
		mu.Lock()
		sql := slices.Clone(queries)
		mu.Unlock()
		var headers []string
		for key := range res.Header {
			if key != "Set-Cookie" && key != "Date" && key != "X-Request-Id" {
				headers = append(headers, key)
			}
		}
		slices.Sort(headers)
		probes = append(probes, probe{address, res.Status, res.Body, headers,
			len(jobs.Pushed[social.DeliverInvite]()) - before, sql})
	}
	for _, p := range probes[1:] {
		first := probes[0]
		if p.status != first.status || p.body != first.body || !slices.Equal(p.headers, first.headers) || p.jobs != first.jobs {
			t.Errorf("%s answered %d %s %v with %d jobs; %s %d %s %v with %d", p.address, p.status, p.body, p.headers, p.jobs,
				first.address, first.status, first.body, first.headers, first.jobs)
		}
		if !slices.Equal(p.sql, first.sql) {
			t.Errorf("%s ran other queries than %s:\n%s\n---\n%s", p.address, first.address,
				strings.Join(p.sql, "\n"), strings.Join(first.sql, "\n"))
		}
	}

	// The jobs: an email for the unknown address only.
	for _, job := range jobs.Pushed[social.DeliverInvite]() {
		if strings.Contains(job.Job.Address, "@") {
			t.Errorf("a job holds an address in plain text: %q", job.Job.Address)
		}
		client.Attempt(job.Job).AssertSucceeded()
	}
	sent := inviteEmails(emails)
	if len(sent) != 1 || !sent[0].HasTo("unknown@example.org") {
		t.Fatalf("sent %d emails", len(sent))
	}
	// Jonas, who has an account, gets a friend request and nothing by email;
	// Mara doesn't see that request, so she can't tell whose address it was.
	client.AssertDatabaseHas("connections", db.Values{"from_user_id": mara.ID, "status": "pending", "hidden_from_sender": true})
	asMara.Get("/friends").AssertProp("requests.sent", []any{})
	found := asMara.GetJSON("/friends/search?q=jonas").JSON[searchResults]()
	if len(found.Results) != 1 || found.Results[0]["state"] != "" {
		t.Errorf("the search tells: %v", found.Results)
	}
	client.AssertDatabaseMissing("connections", db.Values{"from_user_id": mara.ID, "to_user_id": lea.ID})
}

func TestAnAddressWithAnAccountGetsTheRecommendationInTheApp(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	story := readableStory(t, client, mara, "In app")
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Emails: []string{"JONAS@example.com"}})

	emails.AssertNothingSent()
	asJonas := client.ActingAs(&jonas)
	asJonas.Get("/friends").AssertProp("requests.incoming.0.handle", "mara")
	if cards := asJonas.Get("/friends").Prop[[]social.Card]("inbox"); len(cards) != 1 {
		t.Errorf("inbox has %d", len(cards))
	}
	// Accepting makes them friends, and Mara sees him then.
	asJonas.From("/friends").PutJSON("/friend-requests/mara", map[string]any{"accept": true}).AssertRedirect("/friends")
	client.ActingAs(&mara).Get("/friends").AssertProp("friends.list.0.handle", "jonas")
}

func TestInvitesPerAddressAreLimited(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	senders := []models.User{}
	for _, h := range []string{"one", "two", "three", "four"} {
		senders = append(senders, person(t, client, h))
	}
	send := func(u models.User, address string) {
		client.ActingAs(&u).PostJSON("/recommendations", recommendBody{Emails: []string{address}}).AssertOK()
	}

	send(senders[0], "target@example.org")
	send(senders[0], "target@example.org") // once per sender, ever
	send(senders[1], "target@example.org")
	send(senders[2], "target@example.org")
	send(senders[3], "target@example.org") // a fourth within 30 days
	if n := len(inviteEmails(emails)); n != 3 {
		t.Errorf("%d emails, want 3", n)
	}
	client.Travel(31 * 24 * time.Hour)
	send(senders[3], "target@example.org")
	send(senders[0], "target@example.org")
	if n := len(inviteEmails(emails)); n != 4 {
		t.Errorf("%d emails after 30 days, want 4", n)
	}
}

func TestASenderSendsAtMostTenInviteEmailsADay(t *testing.T) {
	client := tests.New(t)
	mailtest.New(client)
	mara := person(t, client, "mara")
	asMara := client.ActingAs(&mara)
	for i := range 2 {
		asMara.PostJSON("/recommendations", recommendBody{Emails: []string{
			fmt.Sprintf("a%d@example.org", i), fmt.Sprintf("b%d@example.org", i), fmt.Sprintf("c%d@example.org", i),
			fmt.Sprintf("d%d@example.org", i), fmt.Sprintf("e%d@example.org", i),
		}}).AssertOK()
	}
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{"one.more@example.org"}}).AssertInvalid("emails")
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{"a@x.org", "b@x.org", "c@x.org", "d@x.org", "e@x.org", "f@x.org"}}).
		AssertInvalid("emails")
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{"not an address"}}).AssertInvalid("emails")
}

// The plain address of an invite reaches neither the database (any table:
// invites, jobs, failed jobs, events, ai_calls…) nor the logs.
func TestAnInvitedAddressIsStoredNowhere(t *testing.T) {
	var logs bytes.Buffer
	var mu sync.Mutex
	capture := laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.Logger = slog.New(slog.NewTextHandler(lockedWriter{&mu, &logs}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	client := tests.New(t, laraveltest.Queue("database"), capture)
	mailtest.New(client)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Private address")
	const address = "secret.reader@example.org"
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Emails: []string{address}, Note: "Hi"})

	scan := func(when string) {
		t.Helper()
		rows, err := db.From(client.Context()).QueryContext(client.Context(),
			`select table_name from information_schema.tables where table_schema = 'public' and table_type = 'BASE TABLE'`)
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		for rows.Next() {
			var name string
			_ = rows.Scan(&name)
			tables = append(tables, name)
		}
		rows.Close()
		for _, table := range tables {
			var n int
			err := db.From(client.Context()).QueryRowContext(client.Context(),
				fmt.Sprintf(`select count(*) from %q t where t::text ilike '%%' || $1 || '%%'`, table), "secret.reader").Scan(&n)
			if err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				t.Errorf("%s: the address is in %s", when, table)
			}
		}
	}
	client.AssertDatabaseCount("jobs", 1)
	scan("queued")
	client.Command("queue:work --queue=mail --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 0)
	client.AssertDatabaseHas("invites", db.Values{"inviter_id": mara.ID})
	scan("sent")

	mu.Lock()
	defer mu.Unlock()
	if strings.Contains(strings.ToLower(logs.String()), "secret.reader") {
		t.Errorf("the address is in the logs:\n%s", logs.String())
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.w.Write(p)
}

func TestSigningUpThroughAnInviteLinkMakesFriendsAtOnce(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"REGISTRATION_OPEN": "false"}))
	mailtest.New(client)
	mara := person(t, client, "mara")
	asMara := client.ActingAs(&mara).From("/friends")
	link := asMara.Post("/invite-links", nil).AssertRedirect("/friends").Flash[string]("inviteLink")
	if link == "" {
		t.Fatal("no link was shown")
	}
	path := strings.TrimPrefix(link, "http://localhost")
	if u, err := url.Parse(link); err == nil {
		path = u.Path
	}

	// Sign-up is closed, but not with the invite in the session.
	guest := client.NewBrowser()
	guest.Get("/register").AssertProp("open", false)
	guest.Get(path).AssertOK().AssertInertia("Invites/Show").AssertProp("state", "open").AssertProp("inviter", "mara").
		AssertHeader("X-Robots-Tag", "noindex")
	guest.Get("/register").AssertProp("open", true)
	guest.Post("/register", signUp("newbie", "newbie@example.org")).AssertRedirect("/email/verify")
	client.AssertDatabaseHas("users", db.Values{"handle": "newbie"})
	asMara.Get("/friends").AssertProp("friends.list.0.handle", "newbie")

	// Single use.
	client.NewBrowser().Get(path).AssertProp("state", "used")
	other := person(t, client, "other")
	client.ActingAs(&other).From(path).Post(path+"/acceptance", nil).AssertRedirect("/friends")
	client.AssertDatabaseMissing("connections", db.Values{"from_user_id": other.ID})
}

func TestASignedInPersonAcceptsAnInviteLink(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	link := client.ActingAs(&mara).From("/friends").Post("/invite-links", nil).Flash[string]("inviteLink")
	u, _ := url.Parse(link)

	client.ActingAs(&mara).Get(u.Path).AssertProp("state", "own")
	asJonas := client.ActingAs(&jonas)
	asJonas.Get(u.Path).AssertProp("state", "open")
	// Opening the page makes nobody friends; the POST does.
	client.AssertDatabaseCount("connections", 0)
	asJonas.Post(u.Path+"/acceptance", nil).AssertRedirect("/friends")
	asJonas.Get("/friends").AssertProp("friends.list.0.handle", "mara")
}

func TestAPersonWithASignedOutInviteIsSentBackAfterSigningIn(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	hashed, err := hash.Make(client.Context(), "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	person(t, client, "jonas", func(u *models.User) { u.Password = &hashed })
	link := client.ActingAs(&mara).From("/friends").Post("/invite-links", nil).Flash[string]("inviteLink")
	u, _ := url.Parse(link)
	guest := client.NewBrowser()
	guest.Get(u.Path).AssertProp("mayRegister", true).AssertProp("signedIn", false)
	guest.WithoutRedirects().From("/login").
		Post("/login", url.Values{"email": {"jonas@example.com"}, "password": {"correct horse battery"}}).
		AssertRedirect(u.Path)
	guest.Get(u.Path).AssertProp("signedIn", true).AssertProp("state", "open")
}

func TestOpenInviteLinksAreLimitedAndCanBeTakenBack(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	asMara := client.ActingAs(&mara).From("/friends")
	for range 20 {
		asMara.Post("/invite-links", nil).AssertRedirect("/friends")
		client.Travel(4 * time.Second)
	}
	asMara.Post("/invite-links", nil).AssertInvalid("invite")
	links := asMara.Get("/friends").Prop[[]map[string]any]("inviteLinks")
	if len(links) != 20 {
		t.Fatalf("%d links", len(links))
	}
	asMara.Delete(fmt.Sprintf("/invite-links/%v", links[0]["id"])).AssertRedirect("/friends")
	asMara.Post("/invite-links", nil).AssertRedirect("/friends")
	client.Travel(31 * 24 * time.Hour)
	client.Attempt(social.PruneInvites{}).AssertSucceeded()
	client.AssertDatabaseCount("invites", 0)
}

func TestSigningUpWithAnInvitedAddressBringsTheInvites(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Waiting for you")
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Emails: []string{"later@example.org"}})
	if len(inviteEmails(emails)) != 1 {
		t.Fatal("no invite email")
	}

	// Signing up with the address (not through the link): once verified,
	// a friend request from Mara and the recommendation in the inbox.
	guest := client.NewBrowser()
	guest.Post("/register", signUp("later", "later@example.org")).AssertRedirect("/email/verify")
	verification := emails.Queued[accounts.VerificationEmail]()
	if len(verification) != 1 {
		t.Fatalf("%d verification emails", len(verification))
	}
	link, _ := url.Parse(verification[0].Mailable.URL)
	guest.Get(link.RequestURI()).AssertRedirect("/login").
		AssertFlash("toast", "Your email is confirmed. You can now sign in with it.")
	guest.Post("/login", url.Values{"email": {"later@example.org"}, "password": {"correct horse battery"}}).
		AssertRedirect("/stream")
	guest.Get("/friends").AssertProp("requests.incoming.0.handle", "mara")
	if cards := guest.Get("/friends").Prop[[]social.Card]("inbox"); len(cards) != 1 {
		t.Errorf("inbox has %d", len(cards))
	}
}
