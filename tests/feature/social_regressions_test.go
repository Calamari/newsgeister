package feature_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"app/internal/store"
	"app/models"
	"app/moderation"
	"app/services"
	"app/social"
	"app/tests"
)

// Regression tests for what the phase 5 review found; each names the
// finding it covers (docs/planning/results/phase-05-social.md).

// M1: a request by handle that takes over the hidden request an email
// invite made is dated when it was sent, like any other, so the "Sent" list
// can't tell which handle has an address the sender emailed.
func TestTheSentListDoesNotDateAnEmailedAddress(t *testing.T) {
	client := tests.New(t)
	mailtest.New(client)
	mara := person(t, client, "mara")
	person(t, client, "jonas")
	person(t, client, "lea")
	asMara := client.ActingAs(&mara).From("/friends")
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{"jonas@example.com", "x@example.org"}}).AssertOK()
	// The email invite's request is hidden from Mara.
	asMara.Get("/friends").AssertProp("requests.sent", []any{})

	client.Travel(10 * 24 * time.Hour)
	asMara.PostJSON("/friend-requests", map[string]any{"handle": "lea"}).AssertRedirectBack()
	asMara.PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertRedirectBack()
	sent := asMara.Get("/friends").Prop[[]store.Person]("requests.sent")
	if len(sent) != 2 || !sent[0].Since.Equal(sent[1].Since) {
		t.Fatalf("sent = %+v, want jonas and lea, both dated now", sent)
	}
	if sent[0].Handle != "lea" {
		sent[0], sent[1] = sent[1], sent[0]
	}
	var created, updated time.Time
	if err := db.From(client.Context()).QueryRowContext(client.Context(), `
		select created_at, updated_at from connections where from_user_id = $1 and to_user_id = (select id from users where handle = 'jonas')`,
		mara.ID).Scan(&created, &updated); err != nil {
		t.Fatal(err)
	}
	if lea := sent[0].Since; created.Truncate(time.Second) != lea || updated.Truncate(time.Second) != lea {
		t.Errorf("jonas's request is stored as created %s, updated %s; want both %s, as lea's", created, updated, lea)
	}
}

// edges describes the friend connections as from→to: status, with
// "(hidden)" for those hidden from their sender.
func edges(t *testing.T, client *laraveltest.Client) string {
	t.Helper()
	rows, err := db.From(client.Context()).QueryContext(client.Context(), `
		select f.handle::text, u.handle::text, c.status, c.hidden_from_sender from connections c
		join users f on f.id = c.from_user_id join users u on u.id = c.to_user_id
		order by f.handle, u.handle`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var from, to, status string
		var hidden bool
		if err := rows.Scan(&from, &to, &status, &hidden); err != nil {
			t.Fatal(err)
		}
		if hidden {
			status += " (hidden)"
		}
		list = append(list, from+"→"+to+": "+status)
	}

	return strings.Join(list, ", ")
}

// M2: an email invite to an account's address never makes friends or
// answers a request. Friends, or a request either way: the inbox only,
// edges untouched. The account declined the sender: nothing. Nothing
// between them: a request the sender can't see, and the inbox.
func TestAnEmailInviteNeverMakesFriends(t *testing.T) {
	for _, tc := range []struct {
		name     string
		before   func(t *testing.T, client *laraveltest.Client, mara, jonas models.User)
		edges    string
		friends  bool
		inInbox  bool
		incoming int
	}{
		{
			name:     "nothing between them",
			before:   func(*testing.T, *laraveltest.Client, models.User, models.User) {},
			edges:    "mara→jonas: pending (hidden)",
			inInbox:  true,
			incoming: 1,
		},
		{
			name: "jonas asked mara",
			before: func(t *testing.T, client *laraveltest.Client, mara, jonas models.User) {
				client.ActingAs(&jonas).From("/friends").PostJSON("/friend-requests", map[string]any{"handle": "mara"}).AssertRedirectBack()
			},
			edges:   "jonas→mara: pending",
			inInbox: true,
		},
		{
			name: "mara declined jonas",
			before: func(t *testing.T, client *laraveltest.Client, mara, jonas models.User) {
				client.ActingAs(&jonas).From("/friends").PostJSON("/friend-requests", map[string]any{"handle": "mara"}).AssertRedirectBack()
				client.ActingAs(&mara).From("/friends").PutJSON("/friend-requests/jonas", map[string]any{"accept": false}).AssertRedirectBack()
			},
			edges:   "jonas→mara: declined",
			inInbox: true,
		},
		{
			name: "mara asked jonas",
			before: func(t *testing.T, client *laraveltest.Client, mara, jonas models.User) {
				client.ActingAs(&mara).From("/friends").PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertRedirectBack()
			},
			edges:    "mara→jonas: pending",
			inInbox:  true,
			incoming: 1,
		},
		{
			name: "jonas declined mara",
			before: func(t *testing.T, client *laraveltest.Client, mara, jonas models.User) {
				client.ActingAs(&mara).From("/friends").PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertRedirectBack()
				client.ActingAs(&jonas).From("/friends").PutJSON("/friend-requests/mara", map[string]any{"accept": false}).AssertRedirectBack()
			},
			edges: "mara→jonas: declined",
		},
		{
			name: "friends",
			before: func(t *testing.T, client *laraveltest.Client, mara, jonas models.User) {
				befriend(t, client, mara, jonas)
			},
			edges:   "jonas→mara: accepted, mara→jonas: accepted",
			friends: true,
			inInbox: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t)
			mailtest.New(client)
			mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
			tc.before(t, client, mara, jonas)
			story := readableStory(t, client, mara, "For Jonas")
			asMara := client.ActingAs(&mara)
			sentBefore := asMara.Get("/friends").Prop[[]store.Person]("requests.sent")
			recommend(t, asMara, recommendBody{ItemID: story, Public: true, Emails: []string{"jonas@example.com"}})

			if got := edges(t, client); got != tc.edges {
				t.Errorf("connections: %s, want %s", got, tc.edges)
			}
			if total := asMara.Get("/friends").Prop[float64]("friends.total"); (total == 1) != tc.friends {
				t.Errorf("mara has %v friends, want friends=%v", total, tc.friends)
			}
			// Nothing on Mara's side changes.
			if sent := asMara.Get("/friends").Prop[[]store.Person]("requests.sent"); len(sent) != len(sentBefore) {
				t.Errorf("mara's sent requests went from %v to %v", sentBefore, sent)
			}
			asJonas := client.ActingAs(&jonas).Get("/friends")
			if inbox := asJonas.Prop[[]social.Card]("inbox"); (len(inbox) == 1) != tc.inInbox {
				t.Errorf("jonas's inbox has %d cards, want delivered=%v", len(inbox), tc.inInbox)
			}
			if incoming := asJonas.Prop[[]store.Person]("requests.incoming"); len(incoming) != tc.incoming {
				t.Errorf("jonas's incoming requests = %+v, want %d", incoming, tc.incoming)
			}
		})
	}
}

// m6: a declined request stays declined. Taking it back hides it from the
// sender; asking again shows "requested" again but never reaches the
// decliner a second time.
func TestADeclinedRequestStaysDeclinedAfterCancelling(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	asMara := client.ActingAs(&mara).From("/friends")
	asJonas := client.ActingAs(&jonas).From("/friends")
	for round := range 3 {
		asMara.PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertFlash("toast", "Request sent.")
		incoming := asJonas.Get("/friends").Prop[[]store.Person]("requests.incoming")
		if want := round == 0; (len(incoming) == 1) != want {
			t.Errorf("round %d: jonas sees %d incoming requests, want shown=%v", round, len(incoming), want)
		}
		if round == 0 {
			asJonas.PutJSON("/friend-requests/mara", map[string]any{"accept": false}).AssertRedirectBack()
		}
		// After the decline Mara still sees "requested"...
		asMara.Get("/friends").AssertProp("requests.sent.0.handle", "jonas")
		// ...and taking it back removes it from her view only.
		asMara.DeleteJSON("/friend-requests/jonas").AssertRedirectBack()
		asMara.Get("/friends").AssertProp("requests.sent", []any{})
		client.AssertDatabaseHas("connections", db.Values{"from_user_id": mara.ID, "status": "declined", "hidden_from_sender": true})
	}
}

// M4: the email limit is 10 over any 24 hours, rolling, and counts every
// submitted address, whatever becomes of it.
func TestEmailInvitesAreLimitedOverAnyTwentyFourHours(t *testing.T) {
	client := tests.New(t)
	mailtest.New(client)
	mara := person(t, client, "mara")
	person(t, client, "jonas")
	asMara := client.ActingAs(&mara)
	sent := 0
	for i := range 40 {
		res := asMara.PostJSON("/recommendations", recommendBody{Emails: []string{fmt.Sprintf("p%d@example.org", i)}})
		if res.Status == 200 {
			sent++
		}
		client.Travel(36 * time.Minute) // 40 × 36 min = 24 h
	}
	if sent != 10 {
		t.Errorf("%d email invites over 24 hours, want 10", sent)
	}

	// Every submitted address counts: an account's, an opted-out one and
	// unknown ones alike.
	client.Travel(24 * time.Hour)
	exec(t, client.Context(), `insert into email_suppressions (email_hmac, created_at) values ($1, now())`,
		emailHMAC(t, client, "gone@example.org"))
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{
		"jonas@example.com", "gone@example.org", "a@example.org", "b@example.org", "c@example.org"}}).AssertOK()
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{
		"d@example.org", "e@example.org", "f@example.org", "g@example.org", "h@example.org"}}).AssertOK()
	res := asMara.PostJSON("/recommendations", recommendBody{Emails: []string{"i@example.org"}}).AssertInvalid("emails")
	if !strings.Contains(string(res.Body), "24 hours") {
		t.Errorf("the limit's message = %s, want it to say 24 hours", res.Body)
	}
	client.Travel(24*time.Hour + time.Second)
	asMara.PostJSON("/recommendations", recommendBody{Emails: []string{"i@example.org"}}).AssertOK()
}

// The note and the story's title are escaped in the invite email's HTML.
func TestTheInviteEmailEscapesUserText(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, `<img src=x onerror=alert(1)>`)
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Emails: []string{"a@example.org"},
		Note: `<script>alert(1)</script> & <b>x</b>`})
	sent := inviteEmails(emails)
	if len(sent) != 1 {
		t.Fatalf("%d invite emails, want 1", len(sent))
	}
	if strings.Contains(sent[0].HTML, "<script>") || strings.Contains(sent[0].HTML, "<img src=x") ||
		strings.Contains(sent[0].HTML, "<b>x</b>") {
		t.Errorf("the invite email has user text unescaped:\n%s", sent[0].HTML)
	}
}

// m8: page parameters are clamped on every paginated list: missing, not a
// number or below 1 is page 1; huge is the last page; the friends' feed
// stops at 50.
func TestHugePageNumbersAreClamped(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara", paid)
	asMara := client.ActingAs(&mara)
	const huge = "922337203685477581"
	for _, tc := range []struct {
		path, prop string
		want       float64
	}{
		{"/@mara/recommends?page=" + huge, "page", 1000},
		{"/@mara/recommends?page=-4", "page", 1},
		{"/@mara/recommends?page=abc", "page", 1},
		{"/friends?inbox=" + huge, "inboxPage", 1000},
		{"/friends?feed=" + huge, "feedPage", 50},
		{"/friends?feed=51", "feedPage", 50},
		{"/friends?friends=" + huge, "friends.page", 1000},
		{"/friends?friends=-1&inbox=x", "friends.page", 1},
		{"/stream?page=" + huge, "page", 1000},
		{"/stream?page=abc", "page", 1},
		{"/saved?page=" + huge, "page", 1000},
		{"/saved?page=-9", "page", 1},
	} {
		asMara.Get(tc.path).AssertOK().AssertProp(tc.prop, tc.want)
	}
	client.Get("/@mara/recommends?page="+huge).AssertOK().AssertProp("page", 1000.0)
	asMara.Get("/friends?feed=50").AssertProp("feedMore", false).AssertProp("feedPages", 50.0)
}

// m9: a recipients-only recommendation must reach someone after the
// handles that aren't friends (or are hidden by a block) are left out, and
// the answer is the same for all of them.
func TestARecipientsOnlyRecommendationMustReachSomeone(t *testing.T) {
	client := tests.New(t)
	lea := person(t, client, "lea", paid)
	mara := person(t, client, "mara")
	person(t, client, "jonas")
	befriend(t, client, lea, mara)
	client.ActingAs(&mara).From("/settings").PostJSON("/blocks", map[string]any{"handle": "lea"}).AssertRedirect("/settings")
	story := readableStory(t, client, lea, "Nobody")
	asLea := client.ActingAs(&lea)

	var answers []string
	for _, friends := range [][]string{{"jonas"}, {"mara"}, {"nobody_here"}, {}} {
		res := asLea.PostJSON("/recommendations", recommendBody{ItemID: story, Friends: friends}).AssertInvalid("friends")
		answers = append(answers, fmt.Sprint(res.JSON[map[string]any]()))
	}
	for _, a := range answers[1:] {
		if a != answers[0] {
			t.Errorf("the answers differ by recipient: %q", answers)
		}
	}
	if !strings.Contains(answers[0], "Pick at least one friend") {
		t.Errorf("answer = %s, want it to ask for a friend", answers[0])
	}
	client.AssertDatabaseCount("recommendations", 0)
}

// m11: whoever may see a public recommendation may open, vote on and save
// its story, strangers too; that changes only their own stream. Someone the
// recommender blocked may too, as a refusal would tell them about the
// block; someone who blocked the recommender may not.
func TestAStrangerMayActOnAPubliclyRecommendedItem(t *testing.T) {
	client := tests.New(t)
	mara, stranger := person(t, client, "mara"), person(t, client, "stranger")
	blocked, blocking := person(t, client, "blocked"), person(t, client, "blocking")
	story := readableStory(t, client, mara, "Open to all")
	recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Public: true})
	client.ActingAs(&mara).From("/settings").PostJSON("/blocks", map[string]any{"handle": "blocked"}).AssertRedirect("/settings")
	client.ActingAs(&blocking).From("/settings").PostJSON("/blocks", map[string]any{"handle": "mara"}).AssertRedirect("/settings")

	for _, who := range []*models.User{&stranger, &blocked} {
		as := client.ActingAs(who)
		as.PutJSON(fmt.Sprintf("/items/%d/vote", story), map[string]any{"value": 1}).AssertNoContent()
		as.PutJSON(fmt.Sprintf("/items/%d/save", story), nil).AssertNoContent()
		as.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", story)).AssertFound()
	}

	other := client.ActingAs(&blocking)
	other.PutJSON(fmt.Sprintf("/items/%d/vote", story), map[string]any{"value": 1}).AssertNotFound()
	other.PutJSON(fmt.Sprintf("/items/%d/save", story), nil).AssertNotFound()
	other.WithoutRedirects().Get(fmt.Sprintf("/items/%d/open", story)).AssertNotFound()
}

// M5: deliveries to an account's address follow the rules of invite
// emails: one per sender and address ever, InvitesPerAddress per address
// in 30 days from anyone, and nothing from a sender the account declined.
func TestInAppDeliveriesByEmailFollowThePerAddressLimits(t *testing.T) {
	inbox := func(client *laraveltest.Client, user models.User) int {
		return len(client.ActingAs(&user).Get("/friends").Prop[[]social.Card]("inbox"))
	}
	t.Run("declined", func(t *testing.T) {
		client := tests.New(t)
		mailtest.New(client)
		mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
		client.ActingAs(&mara).From("/friends").PostJSON("/friend-requests", map[string]any{"handle": "jonas"}).AssertRedirectBack()
		client.ActingAs(&jonas).From("/friends").PutJSON("/friend-requests/mara", map[string]any{"accept": false}).AssertRedirectBack()
		story := readableStory(t, client, mara, "Again")
		recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Public: true, Emails: []string{"jonas@example.com"}})
		if n := inbox(client, jonas); n != 0 {
			t.Errorf("jonas, who declined mara, got %d deliveries by email from her", n)
		}
	})
	t.Run("one per sender ever", func(t *testing.T) {
		client := tests.New(t)
		mailtest.New(client)
		mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
		befriend(t, client, mara, jonas)
		for i := range 3 {
			story := readableStory(t, client, mara, fmt.Sprintf("Story %d", i))
			recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Public: true, Emails: []string{"jonas@example.com"}})
			client.Travel(40 * 24 * time.Hour)
		}
		if n := inbox(client, jonas); n != 1 {
			t.Errorf("jonas got %d deliveries by email from mara, want 1", n)
		}
	})
	t.Run("three per address in 30 days", func(t *testing.T) {
		client := tests.New(t)
		mailtest.New(client)
		jonas := person(t, client, "jonas")
		for i := range 5 {
			sender := person(t, client, fmt.Sprintf("sender_%d", i))
			story := readableStory(t, client, sender, fmt.Sprintf("Story %d", i))
			recommend(t, client.ActingAs(&sender), recommendBody{ItemID: story, Public: true, Emails: []string{"jonas@example.com"}})
		}
		if n := inbox(client, jonas); n != 3 {
			t.Errorf("jonas's address got %d deliveries in 30 days, want 3", n)
		}
		client.AssertDatabaseCount("invite_sends", 3)
	})
}

// m10: a report outlives what it reports, with a copy of the text for the
// admin; a hidden comment can still be deleted by its author.
func TestDeletingAReportedCommentKeepsTheReport(t *testing.T) {
	client := tests.New(t)
	mara, jonas, lea := person(t, client, "mara"), person(t, client, "jonas"), person(t, client, "lea")
	befriend(t, client, mara, jonas)
	befriend(t, client, mara, lea)
	story := readableStory(t, client, mara, "Reported")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Public: true, Note: "My note"})
	c := client.ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "abuse"}).
		JSON[commentAnswer]().Comment
	asLea := client.ActingAs(&lea)
	asLea.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "commentId": c.ID, "reason": "harassment"}).AssertNoContent()
	asLea.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "spam"}).AssertNoContent()

	admin := asAdmin(client).From("/admin/reports")
	var commentReport, noteReport store.AdminReport
	for _, r := range admin.Get("/admin/reports").Prop[[]store.AdminReport]("reports") {
		if r.Kind == "comment" {
			commentReport = r
		} else {
			noteReport = r
		}
	}
	if commentReport.Text != "abuse" || commentReport.Author != "jonas" || noteReport.Text != "My note" || noteReport.Author != "mara" {
		t.Fatalf("reports = %+v, %+v", commentReport, noteReport)
	}
	admin.PatchJSON(fmt.Sprintf("/admin/reports/%d", commentReport.ID), map[string]any{
		"action": "hide", "basis": "terms", "ground": moderation.Grounds["terms"][1], "statement": "Abuse of another person.",
	}).AssertRedirect("/admin/reports")

	// The author deletes the hidden comment; the report stays, with its
	// copy of the text.
	client.ActingAs(&jonas).DeleteJSON(fmt.Sprintf("/comments/%d", c.ID)).AssertNoContent()
	client.AssertDatabaseMissing("comments", db.Values{"id": c.ID})
	client.AssertDatabaseHas("reports", db.Values{"id": commentReport.ID, "target": "comment", "comment_id": nil,
		"snapshot": "abuse", "author_id": jonas.ID})
	hidden := admin.Get("/admin/reports?status=hidden").Prop[[]store.AdminReport]("reports")
	if len(hidden) != 1 || hidden[0].Text != "abuse" || hidden[0].Author != "jonas" || !hidden[0].Deleted {
		t.Errorf("hidden reports = %+v, want the deleted comment's copy", hidden)
	}

	// Deleting the recommendation keeps the note's report too.
	exec(t, client.Context(), `delete from recommendations where id = $1`, rec.ID)
	open := admin.Get("/admin/reports").Prop[[]store.AdminReport]("reports")
	if len(open) != 1 || open[0].Text != "My note" || open[0].Author != "mara" || !open[0].Deleted {
		t.Errorf("open reports = %+v, want the deleted note's copy", open)
	}
	admin.PatchJSON(fmt.Sprintf("/admin/reports/%d", noteReport.ID), map[string]any{"action": "dismiss"}).AssertRedirect("/admin/reports")
	client.AssertDatabaseHas("reports", db.Values{"id": noteReport.ID, "status": "dismissed"})
}

// M3: while sign-up is closed, an invite link someone used first lets
// nobody else in, even a browser that opened it before.
func TestAUsedInviteLinkRefusesTheNextSignUp(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"REGISTRATION_OPEN": "false"}))
	mailtest.New(client)
	mara := person(t, client, "mara")
	link := client.ActingAs(&mara).From("/friends").Post("/invite-links", nil).Flash[string]("inviteLink")
	path := link[strings.Index(link, "/invites/"):]
	first, second := client.NewBrowser(), client.NewBrowser()
	first.Get(path).AssertOK()
	second.Get(path).AssertOK()

	first.From("/register").Post("/register", signUp("first", "first@example.org")).AssertRedirect("/email/verify")
	second.From("/register").Post("/register", signUp("second", "second@example.org")).
		AssertRedirect("/register").AssertFlash("toast", social.ErrInviteUsed.Error())
	client.AssertDatabaseHas("users", db.Values{"handle": "first"})
	client.AssertDatabaseMissing("users", db.Values{"handle": "second"})
}

// m7: the shared unread count stops at store.UnreadCap; the app shows
// "99+" from there.
func TestTheUnreadCountStopsAtTheCap(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	story := readableStory(t, client, mara, "Many")
	exec(t, client.Context(), `
		with recs as (
			insert into recommendations (from_user_id, item_id, public, created_at)
			select $1, $2, true, now() from generate_series(1, 150) returning id)
		insert into recommendation_recipients (recommendation_id, user_id, created_at) select id, $3, now() from recs`,
		mara.ID, story, jonas.ID)
	client.ActingAs(&jonas).Get("/settings").AssertProp("friendsUnread", float64(store.UnreadCap))
}

// Nit: invite addresses are other people's, so an invalid recommend form
// doesn't keep them in the session as old input.
func TestInviteAddressesAreNotKeptAsOldInput(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Flash")
	client.ActingAs(&mara).From("/stream").Post("/recommendations", url.Values{
		"itemId": {fmt.Sprint(story)}, "emails[]": {"jonas@example.com"}, "note": {strings.Repeat("x", 4*501)},
	}).AssertRedirect("/stream").AssertSessionHasInput("note", strings.Repeat("x", 4*501)).AssertSessionMissingInput("emails")
}

// Nit: the opt-out link is signed with a key of its own, derived from
// EMAIL_HMAC_KEY; a signature made with EMAIL_HMAC_KEY itself (the earlier
// links) is refused.
func TestTheOptOutLinkHasAKeyOfItsOwn(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	mac := emailHMAC(t, client, "jonas@example.com")
	code := social.OptOutCode(ctx, mac)
	if got, ok := social.ParseOptOutCode(ctx, code); !ok || !bytes.Equal(got, mac) {
		t.Fatalf("ParseOptOutCode(OptOutCode) = %x, %v", got, ok)
	}
	old := hmac.New(sha256.New, services.From(ctx).Social.EmailKey)
	old.Write([]byte("opt-out:"))
	old.Write(mac)
	enc := base64.RawURLEncoding
	if _, ok := social.ParseOptOutCode(ctx, enc.EncodeToString(mac)+"."+enc.EncodeToString(old.Sum(nil)[:16])); ok {
		t.Error("an opt-out code signed with EMAIL_HMAC_KEY itself is accepted")
	}
	client.Get("/opt-out/" + code).AssertOK()
}

// m12: every foreign key of the social tables has an index that starts with
// it, so deleting a user or a recommendation doesn't scan these tables.
func TestTheSocialForeignKeysAreIndexed(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	rows, err := db.From(ctx).QueryContext(ctx, `
		select c.conrelid::regclass::text, a.attname
		from pg_constraint c
		join pg_attribute a on a.attrelid = c.conrelid and a.attnum = c.conkey[1]
		where c.contype = 'f'
			and c.conrelid::regclass::text = any($1)
			and not exists (
				select 1 from pg_index i
				where i.indrelid = c.conrelid and i.indkey[0] = c.conkey[1])`,
		[]string{"connections", "recommendations", "recommendation_recipients", "comments",
			"invites", "invite_sends", "email_suppressions", "reports", "limit_uses"})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s.%s is a foreign key without an index", table, column)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
