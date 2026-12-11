package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"app/database/factories"
	"app/internal/domain"
	"app/limits"
	"app/models"
	"app/moderation"
	"app/notices"
	"app/tests"
)

// page is the address of a page on this site (APP_URL, whatever the
// environment sets it to).
func page(client *laraveltest.Client, path string) string {
	return strings.TrimSuffix(config.From(client.Context()).App.URL, "/") + path
}

// notice is the notice form's body (Art. 16 DSA) as a guest sends it.
func notice(location, email string) map[string]any {
	return map[string]any{
		"notice": true, "location": location, "reason": "illegal",
		"explanation": "This page insults a named person.", "name": "Erika Muster", "email": email, "goodFaith": true,
	}
}

func queuedTo(emails *mailtest.Fake, address, subject string) []notices.Email {
	var out []notices.Email
	for _, m := range emails.Queued[notices.Email]() {
		if m.HasTo(address) && (subject == "" || m.Mailable.Subject == subject) {
			out = append(out, m.Mailable)
		}
	}

	return out
}

func TestAGuestReportsAnyPageWithANotice(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	person(t, client, "mara")

	client.Get("/reports/new?location="+url.QueryEscape(page(client, "/@mara/recommends"))).AssertOK().
		AssertInertia("Reports/New").AssertProp("location", page(client, "/@mara/recommends")).AssertProp("signedIn", false)
	// Somewhere else is not ours to judge.
	client.Get("/reports/new?location="+url.QueryEscape("https://elsewhere.example/page")).AssertProp("location", "")

	client.PostJSON("/reports", map[string]any{"notice": true, "reason": "illegal"}).
		AssertInvalid("explanation", "location", "goodFaith")
	client.PostJSON("/reports", notice("https://elsewhere.example/page", "")).AssertInvalid("location")

	client.WithHeader("Accept-Language", "de-DE,de;q=0.9").
		PostJSON("/reports", notice(page(client, "/@mara/recommends"), "Erika@Example.org")).AssertNoContent()
	client.AssertDatabaseHas("reports", db.Values{
		"target": "page", "reporter_id": nil, "reporter_name": "Erika Muster", "good_faith": true,
		"location": page(client, "/@mara/recommends"), "explanation": "This page insults a named person.",
	})
	client.AssertDatabaseMissing("reports", db.Values{"reporter_email": "erika@example.org"})

	// The confirmation of receipt, in the reporter's language.
	got := queuedTo(emails, "erika@example.org", "")
	if len(got) != 1 || got[0].Subject != "Wir haben deine Meldung erhalten" {
		t.Fatalf("want one German confirmation, got %+v", got)
	}
	if !strings.Contains(strings.Join(got[0].Lines, "\n"), page(client, "/@mara/recommends")) {
		t.Errorf("the confirmation doesn't say where: %v", got[0].Lines)
	}

	// The form is a guest page: it shows the same to people signed in.
	mara := person(t, client, "mara2")
	client.ActingAs(&mara).Get("/reports/new").AssertOK().AssertProp("signedIn", true)
}

func TestOneAddressGetsAFewConfirmationsADay(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	person(t, client, "mara")
	for range limits.ReportReceiptsPerDay + 1 {
		client.PostJSON("/reports", notice(page(client, "/@mara/recommends"), "victim@example.org")).AssertNoContent()
	}
	if got := queuedTo(emails, "victim@example.org", ""); len(got) != limits.ReportReceiptsPerDay {
		t.Errorf("want %d confirmations, got %d", limits.ReportReceiptsPerDay, len(got))
	}
	client.Travel(domain.Day + 1)
	client.PostJSON("/reports", notice(page(client, "/@mara/recommends"), "victim@example.org")).AssertNoContent()
	if got := queuedTo(emails, "victim@example.org", ""); len(got) != limits.ReportReceiptsPerDay+1 {
		t.Errorf("the next day: want one more confirmation, got %d in all", len(got))
	}
}

type reportedNote struct {
	client         *laraveltest.Client
	emails         *mailtest.Fake
	mara, jonas    models.User
	admin          models.User
	recommendation int64
}

// reportNote has Mara's public note reported by a guest who gives an
// address and by Jonas, signed in.
func reportNote(t *testing.T) reportedNote {
	t.Helper()
	client := tests.New(t)
	w := reportedNote{client: client, emails: mailtest.New(client)}
	w.mara, w.jonas = person(t, client, "mara"), person(t, client, "jonas")
	w.admin = client.Create(factories.User.State(factories.Admin))
	story := readableStory(t, client, w.mara, "Reported")
	w.recommendation = recommend(t, client.ActingAs(&w.mara), recommendBody{ItemID: story, Note: "Mr X is a crook"}).ID

	body := notice(page(client, "/@mara/recommends"), "erika@example.org")
	body["recommendationId"] = w.recommendation
	client.PostJSON("/reports", body).AssertNoContent()
	client.ActingAs(&w.jonas).PostJSON("/reports", map[string]any{
		"recommendationId": w.recommendation, "reason": "harassment", "details": "Defamation",
	}).AssertNoContent()
	if len(queuedTo(w.emails, "jonas@example.com", "We received your report")) != 1 {
		t.Fatal("Jonas got no confirmation")
	}

	return w
}

func (w reportedNote) reports(t *testing.T) []int64 {
	t.Helper()
	var ids []int64
	rows, err := db.From(w.client.Context()).QueryContext(w.client.Context(),
		`select id from reports where recommendation_id = $1 order by id`, w.recommendation)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}

	return ids
}

func (w reportedNote) hide(t *testing.T, id int64) {
	t.Helper()
	w.client.ActingAs(&w.admin).From("/admin/reports").PatchJSON(fmt.Sprintf("/admin/reports/%d", id), map[string]any{
		"action": "hide", "basis": "law", "ground": moderation.Grounds["law"][0], "statement": "The note calls a named person a crook without any facts.",
	}).AssertRedirect("/admin/reports")
}

func TestADecisionTellsTheReportersAndTheAuthor(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	if len(ids) != 2 {
		t.Fatalf("want two reports, got %d", len(ids))
	}
	w.hide(t, ids[0])

	// Both reports of the same note are decided; each reporter is told.
	for _, address := range []string{"erika@example.org", "jonas@example.com"} {
		got := queuedTo(w.emails, address, "Our decision on your report")
		if len(got) != 1 || !strings.Contains(got[0].URL, "/objection/reporter") {
			t.Fatalf("%s: want the decision with an objection link, got %+v", address, got)
		}
		if strings.Contains(strings.Join(got[0].Lines, " "), "crook without any facts") {
			t.Error("the reporter is told the facts meant for the author")
		}
	}
	// The author gets one statement of reasons (Art. 17 DSA).
	statements := queuedTo(w.emails, "mara@example.com", "We hid content of yours")
	if len(statements) != 1 {
		t.Fatalf("want one statement of reasons, got %d", len(statements))
	}
	text := strings.Join(statements[0].Lines, "\n")
	for _, want := range []string{"Mr X is a crook", "the law", moderation.Grounds["law"][0], "crook without any facts", "no automated means"} {
		if !strings.Contains(text, want) {
			t.Errorf("the statement lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(statements[0].URL, "/objection/author") || len(statements[0].After) == 0 {
		t.Error("the statement lacks the ways to object")
	}
	for _, m := range queuedTo(w.emails, "mara@example.com", "") {
		if strings.Contains(fmt.Sprint(m), "erika") || strings.Contains(fmt.Sprint(m), "jonas") {
			t.Error("the author learns who reported")
		}
	}

	// The guest's name and address are gone once they are told.
	w.client.AssertDatabaseHas("reports", db.Values{"id": ids[0], "status": "hidden", "reporter_name": nil, "reporter_email": nil})
	for _, kind := range []string{"received", "decided:hidden", "reporter-notified", "author-notified"} {
		w.client.AssertDatabaseHas("report_events", db.Values{"report_id": ids[0], "kind": kind})
	}
	page := w.client.ActingAs(&w.admin).Get("/admin/reports?status=hidden").AssertOK()
	reports := page.Prop[[]map[string]any]("reports")
	if len(reports) != 2 || len(reports[0]["events"].([]any)) < 3 {
		t.Errorf("the admin page lacks the history: %v", reports)
	}
	for _, r := range reports {
		if strings.Contains(fmt.Sprint(r), "erika") || strings.Contains(fmt.Sprint(r), "Erika") {
			t.Error("the admin page shows who reported")
		}
	}
}

func TestEachDecisionTakesOneObjection(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	w.hide(t, ids[0])
	author := queuedTo(w.emails, "mara@example.com", "We hid content of yours")[0].URL
	reporter := queuedTo(w.emails, "jonas@example.com", "Our decision on your report")[0].URL

	w.client.Get(author).AssertOK().AssertInertia("Reports/Objection").
		AssertProp("decision", "hidden").AssertProp("party", "author").
		AssertProp("statement", "The note calls a named person a crook without any facts.")
	w.client.Get(reporter).AssertOK().AssertProp("statement", "")
	// The party is part of the signature.
	w.client.Get(strings.Replace(author, "/author", "/reporter", 1)).AssertForbidden()

	w.client.PostJSON(author, map[string]any{"text": "No"}).AssertInvalid("text")
	w.client.From(author).PostJSON(author, map[string]any{"text": "Mr X was convicted; the note states a fact."}).AssertRedirect(author)
	w.client.PostJSON(author, map[string]any{"text": "And once more, objecting twice."}).AssertInvalid("text")
	w.client.AssertDatabaseHas("report_events", db.Values{"report_id": ids[0], "kind": "objected:author"})

	asAdmin := w.client.ActingAs(&w.admin).From("/admin/reports?status=objected")
	asAdmin.Get("/admin/reports?status=objected").AssertProp("counts.objected", 1.0)
	asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{"outcome": "reversed", "note": "Proven true."}).
		AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("reports", db.Values{"id": ids[0], "status": "dismissed", "objection_outcome": "reversed"})
	w.client.AssertDatabaseHas("recommendations", db.Values{"id": w.recommendation, "note_hidden_at": nil})
	if got := queuedTo(w.emails, "mara@example.com", "Our decision on your objection"); len(got) != 1 ||
		!strings.Contains(strings.Join(got[0].Lines, " "), "reversed") {
		t.Errorf("the author isn't told the outcome: %+v", got)
	}
	// Decided once.
	asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{"outcome": "upheld"}).AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("reports", db.Values{"id": ids[0], "objection_outcome": "reversed"})
	w.client.Get(author).AssertProp("outcome", "reversed")

	// The link ends with the objection window.
	w.client.Travel(moderation.ObjectionWindow + domain.Day)
	w.client.Get(author).AssertForbidden()
}

func TestReversingADismissalHidesWithReasons(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	w.client.ActingAs(&w.admin).From("/admin/reports").PatchJSON(fmt.Sprintf("/admin/reports/%d", ids[0]), map[string]any{"action": "dismiss"}).
		AssertRedirect("/admin/reports")
	if len(queuedTo(w.emails, "mara@example.com", "We hid content of yours")) != 0 {
		t.Fatal("a dismissal sent the author a statement")
	}
	reporter := queuedTo(w.emails, "jonas@example.com", "Our decision on your report")[0].URL
	w.client.From(reporter).PostJSON(reporter, map[string]any{"text": "It is plainly defamatory."}).AssertRedirect(reporter)

	asAdmin := w.client.ActingAs(&w.admin).From("/admin/reports?status=objected")
	route := fmt.Sprintf("/admin/reports/%d/objection", ids[1])
	asAdmin.PatchJSON(route, map[string]any{"outcome": "reversed"}).AssertInvalid("ground")
	asAdmin.PatchJSON(route, map[string]any{"outcome": "reversed", "basis": "law", "ground": moderation.Grounds["law"][0]}).
		AssertInvalid("statement")
	asAdmin.PatchJSON(route, map[string]any{
		"outcome": "reversed", "basis": "law", "ground": moderation.Grounds["law"][0], "statement": "Calls a named person a crook.",
	}).AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("reports", db.Values{"id": ids[1], "status": "hidden", "statement": "Calls a named person a crook."})
	w.client.AssertDatabaseMissing("recommendations", db.Values{"id": w.recommendation, "note_hidden_at": nil})
	if len(queuedTo(w.emails, "mara@example.com", "We hid content of yours")) != 1 {
		t.Error("the author got no statement of reasons")
	}
	if got := queuedTo(w.emails, "jonas@example.com", "Our decision on your objection"); len(got) != 1 {
		t.Errorf("the reporter isn't told the outcome: %d", len(got))
	}
	if got := queuedTo(w.emails, "jonas@example.com", "Our decision on your report"); len(got) != 1 {
		t.Errorf("the reporter got the first decision again: %d", len(got))
	}
}
