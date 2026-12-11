package feature_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/storage"

	internalprivacy "app/internal/privacy"
	"app/models"
	"app/notices"
	"app/tests"
)

// exportWorld is ana, who asks for her data, with a friend (bob) and a
// stranger (cleo) whose private data must stay out of her export.
type exportWorld struct {
	client    *laraveltest.Client
	ana, bob  models.User
	cleo      models.User
	anaRecID  int64
	bobRecID  int64
	storyID   int64
	secretBob []string
}

func newExportWorld(t *testing.T) exportWorld {
	t.Helper()
	client := tests.New(t)
	ana := person(t, client, "ana")
	bob := person(t, client, "bob")
	cleo := person(t, client, "cleo")
	befriend(t, client, ana, bob)
	story := readableStory(t, client, ana, "A story about trains")
	follow(t, client, bob.ID, sourceOf(t, client, story), "filter")
	ctx := client.Context()

	anaRec := recommend(t, client.ActingAs(&ana), recommendBody{ItemID: story, Friends: []string{"bob"}, Note: "ANA-OWN-NOTE"})
	bobRec := recommend(t, client.ActingAs(&bob), recommendBody{ItemID: story, Friends: []string{"ana"}, Note: "BOB-PRIVATE-NOTE"})
	client.ActingAs(&bob).PostJSON(fmt.Sprintf("/recommendations/%d/comments", anaRec.ID),
		map[string]any{"body": "BOB-PRIVATE-COMMENT"}).AssertOK()
	client.ActingAs(&ana).PostJSON(fmt.Sprintf("/recommendations/%d/comments", bobRec.ID),
		map[string]any{"body": "ANA-OWN-COMMENT"}).AssertOK()

	exec(t, ctx, `insert into votes (user_id, item_id, value, reason, created_at, updated_at) values ($1, $2, 1, 'ANA-VOTE-REASON', now(), now())`, ana.ID, story)
	exec(t, ctx, `insert into votes (user_id, item_id, value, reason, created_at, updated_at) values ($1, $2, -1, 'BOB-VOTE-REASON', now(), now())`, bob.ID, story)
	exec(t, ctx, `insert into saves (user_id, item_id, created_at) values ($1, $2, now())`, ana.ID, story)
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'ANA-RULE', '{"version":1,"name":"ANA-RULE"}', true, now(), now())`, ana.ID)
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'CLEO-RULE', '{"version":1,"name":"CLEO-RULE"}', true, now(), now())`, cleo.ID)
	exec(t, ctx, `insert into events (user_id, item_id, kind, at) values ($1, $2, 'open', now())`, ana.ID, story)
	// A friend request from cleo, declined by ana; a request ana sent
	// by email that stays hidden from her (the address had an account).
	exec(t, ctx, `insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at)
		values ($1, $2, 'friend', 'declined', now(), now())`, cleo.ID, ana.ID)
	dora := person(t, client, "dora")
	exec(t, ctx, `insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, hidden_from_sender)
		values ($1, $2, 'friend', 'pending', now(), now(), true)`, ana.ID, dora.ID)
	// An invite by email: only the HMAC is stored.
	exec(t, ctx, `insert into invites (token_hash, inviter_id, email_hmac, expires_at, created_at)
		values ('\x01', $1, '\xdeadbeef', now() + interval '30 days', now())`, ana.ID)
	exec(t, ctx, `insert into reports (reporter_id, recommendation_id, target, snapshot, author_id, reason, status, created_at)
		values ($1, $2, 'note', 'BOB-PRIVATE-NOTE', $3, 'spam: ANA-REPORT', 'open', now())`, ana.ID, bobRec.ID, bob.ID)

	return exportWorld{client: client, ana: ana, bob: bob, cleo: cleo, anaRecID: anaRec.ID, bobRecID: bobRec.ID,
		storyID: story, secretBob: []string{"bob@example.com", "cleo@example.com", "dora@example.com",
			"BOB-PRIVATE-NOTE", "BOB-PRIVATE-COMMENT", "BOB-VOTE-REASON", "CLEO-RULE", "dora"}}
}

func sourceOf(t *testing.T, client *laraveltest.Client, item int64) int64 {
	t.Helper()
	var id int64
	if err := db.From(client.Context()).QueryRowContext(client.Context(), `select source_id from items where id = $1`, item).Scan(&id); err != nil {
		t.Fatal(err)
	}

	return id
}

// exportLink asks for the export as the person and returns the link the
// email carries.
func exportLink(t *testing.T, w exportWorld, emails *mailtest.Fake) string {
	t.Helper()
	w.client.ActingAs(&w.ana).From("/settings").Post("/settings/exports", nil).AssertRedirect("/settings")
	sent := emails.Sent[notices.Email]()
	if len(sent) != 1 {
		t.Fatalf("want one email, got %d", len(sent))
	}
	if !sent[0].HasTo("ana@example.com") {
		t.Errorf("the export email went to %v", sent[0].To)
	}

	return sent[0].Mailable.URL
}

func unzip(t *testing.T, body []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
	}

	return files
}

// §2: the export holds the person's data, JSON that parses, a README, and
// nothing private of anyone else.
func TestDownloadMyDataHoldsThePersonsDataAndNoOneElses(t *testing.T) {
	w := newExportWorld(t)
	emails := mailtest.New(w.client)
	link := exportLink(t, w, emails)

	res := w.client.ActingAs(&w.ana).Get(link).AssertOK()
	res.AssertHeaderContains("Content-Disposition", "attachment")
	files := unzip(t, []byte(res.Body))

	if _, ok := files["README.md"]; !ok {
		t.Fatal("no README.md")
	}
	for _, s := range internalprivacy.Sections {
		content, ok := files[s.File]
		if !ok {
			t.Errorf("no %s", s.File)
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(content), &v); err != nil {
			t.Errorf("%s isn't JSON: %v\n%s", s.File, err, content)
		}
		if !strings.Contains(files["README.md"], s.File) {
			t.Errorf("the README doesn't explain %s", s.File)
		}
	}
	all := strings.Join(func() []string {
		var out []string
		for _, c := range files {
			out = append(out, c)
		}
		return out
	}(), "\n")
	for _, want := range []string{"ana@example.com", "ANA-OWN-NOTE", "ANA-OWN-COMMENT", "ANA-VOTE-REASON", "ANA-RULE",
		"spam: ANA-REPORT", "A story about trains"} {
		if !strings.Contains(all, want) {
			t.Errorf("the export lacks %q", want)
		}
	}
	for _, secret := range w.secretBob {
		if strings.Contains(all, secret) {
			t.Errorf("the export holds another person's %q", secret)
		}
	}
	for _, secret := range []string{"$2a$", "$2y$", "remember_token", "email_hmac", "deadbeef"} {
		if strings.Contains(all, secret) {
			t.Errorf("the export holds %q", secret)
		}
	}
	// Others by handle: bob is a friend and recommended a story to her.
	if !strings.Contains(files["friends.json"], `"bob"`) || !strings.Contains(files["recommendations_received.json"], `"bob"`) {
		t.Errorf("friends or received recommendations lack bob's handle:\n%s\n%s", files["friends.json"], files["recommendations_received.json"])
	}
	if !strings.Contains(files["friend_requests.json"], `"cleo"`) || !strings.Contains(files["friend_requests.json"], "declined by you") {
		t.Errorf("friend requests: %s", files["friend_requests.json"])
	}
	if !strings.Contains(files["invites.json"], `"email"`) {
		t.Errorf("invites: %s", files["invites.json"])
	}
}

func pathOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}

	return u.RequestURI()
}

// §2: the link is the person's alone, signed, and lasts 7 days; one export
// a day.
func TestTheExportLinkIsThePersonsAndExpires(t *testing.T) {
	w := newExportWorld(t)
	emails := mailtest.New(w.client)
	link := exportLink(t, w, emails)
	path := pathOf(t, link)

	// A valid link is hers alone: a 404 for bob, the sign-in for a guest,
	// 403 without its signature.
	w.client.ActingAs(&w.bob).Get(link).AssertNotFound()
	w.client.Get(link).AssertRedirect("/login")
	w.client.ActingAs(&w.ana).Get(strings.Replace(link, "signature=", "signature=0", 1)).AssertForbidden()
	var id int64
	if _, err := fmt.Sscanf(strings.TrimPrefix(path, "/exports/"), "%d", &id); err != nil {
		t.Fatal(err)
	}
	w.client.ActingAs(&w.ana).Get(strings.Split(link, "?")[0]).AssertForbidden()

	// One a day.
	w.client.ActingAs(&w.ana).From("/settings").Post("/settings/exports", nil).AssertInvalid("export")
	w.client.Travel(25 * time.Hour)
	w.client.ActingAs(&w.ana).From("/settings").Post("/settings/exports", nil).AssertRedirect("/settings")
	if n := len(emails.Sent[notices.Email]()); n != 2 {
		t.Errorf("want 2 export emails, got %d", n)
	}

	// After 7 days the link is dead and the purge deletes the file.
	var file string
	if err := db.From(w.client.Context()).QueryRowContext(w.client.Context(), `select path from data_exports where id = $1`, id).Scan(&file); err != nil {
		t.Fatal(err)
	}
	w.client.Travel(7 * 24 * time.Hour)
	w.client.ActingAs(&w.ana).Get(link).AssertForbidden()
	w.client.Command("privacy:prune").AssertSuccessful()
	if ok, _ := storage.Use("local").Exists(w.client.Context(), file); ok {
		t.Error("the expired export's file is still there")
	}
	var left int
	_ = db.From(w.client.Context()).QueryRowContext(w.client.Context(), `select count(*) from data_exports where id = $1`, id).Scan(&left)
	if left != 0 {
		t.Error("the expired export's row is still there")
	}
}
