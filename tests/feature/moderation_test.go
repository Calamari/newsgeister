package feature_test

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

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
	// The address was typed in, so never confirmed: the mail carries
	// nothing the sender chose, not even the page.
	if strings.Contains(strings.Join(got[0].Lines, "\n"), "/@mara") {
		t.Errorf("the confirmation to an unconfirmed address says where: %v", got[0].Lines)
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

func TestEachPartyObjectsOnceToEachDecision(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	w.hide(t, ids[0])
	author := queuedTo(w.emails, "mara@example.com", "We hid content of yours")[0].URL
	reporter := queuedTo(w.emails, "jonas@example.com", "Our decision on your report")[0].URL
	// The statement of reasons is on the report the admin decided.
	if !strings.Contains(author, fmt.Sprintf("/reports/%d/", ids[0])) {
		t.Fatalf("the author's link isn't on the decided report %d: %s", ids[0], author)
	}

	w.client.Get(author).AssertOK().AssertInertia("Reports/Objection").AssertHeader("X-Robots-Tag", "noindex").
		AssertProp("decision", "hidden").AssertProp("party", "author").AssertProp("canObject", true).
		AssertProp("statement", "The note calls a named person a crook without any facts.")
	w.client.Get(reporter).AssertOK().AssertProp("statement", "")
	// The party is part of the signature.
	w.client.Get(strings.Replace(author, "/author", "/reporter", 1)).AssertForbidden()

	w.client.PostJSON(author, map[string]any{"text": "No"}).AssertInvalid("text")
	w.client.From(author).PostJSON(author, map[string]any{"text": "Mr X was convicted; the note states a fact."}).AssertRedirect(author)
	w.client.PostJSON(author, map[string]any{"text": "And once more, objecting twice."}).AssertInvalid("text")
	w.client.AssertDatabaseHas("report_events", db.Values{"report_id": ids[0], "kind": "objected:author"})
	w.client.AssertDatabaseHas("report_objections", db.Values{"report_id": ids[0], "party": "author", "decision": 1, "outcome": nil})
	w.client.Get(author).AssertProp("canObject", false).AssertProp("outcome", "")

	asAdmin := w.client.ActingAs(&w.admin).From("/admin/reports?status=objected")
	asAdmin.Get("/admin/reports?status=objected").AssertProp("counts.objected", 1.0)
	asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{"outcome": "reversed", "note": "Proven true."}).
		AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("report_objections", db.Values{"report_id": ids[0], "party": "author", "outcome": "reversed"})
	// The reversal is the content's: both reports of the note are dismissed
	// now, as a second decision.
	for _, id := range ids {
		w.client.AssertDatabaseHas("reports", db.Values{"id": id, "status": "dismissed", "decision": 2, "basis": nil})
	}
	w.client.AssertDatabaseHas("recommendations", db.Values{"id": w.recommendation, "note_hidden_at": nil})
	if got := queuedTo(w.emails, "mara@example.com", "Our decision on your objection"); len(got) != 1 ||
		!strings.Contains(strings.Join(got[0].Lines, " "), "reversed") || got[0].URL != "" {
		t.Errorf("the author isn't told the outcome (with nothing left to object to): %+v", got)
	}
	// The reporters learn the new decision, with a way to object to it.
	if got := queuedTo(w.emails, "jonas@example.com", "Our decision on your report"); len(got) != 2 ||
		!strings.Contains(got[1].URL, "/objection/reporter") {
		t.Errorf("the reporter isn't told the new decision: %d", len(got))
	}
	// Decided once.
	asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{"outcome": "upheld"}).AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("report_objections", db.Values{"report_id": ids[0], "outcome": "reversed"})
	w.client.Get(author).AssertProp("previous", "reversed").AssertProp("canObject", false)

	// The link ends with the objection window.
	w.client.Travel(moderation.ObjectionWindow + domain.Day)
	w.client.Get(author).AssertForbidden()
}

// Art. 20 DSA gives both the reporter and the author a way to object:
// one's objection doesn't take away the other's.
func TestTheReporterObjectingLeavesTheAuthorTheirObjection(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	w.hide(t, ids[0])
	author := queuedTo(w.emails, "mara@example.com", "We hid content of yours")[0].URL
	var reporter string
	for _, m := range queuedTo(w.emails, "jonas@example.com", "Our decision on your report") {
		reporter = m.URL
	}
	// Jonas's report is ids[1]; the author's link is on ids[0]. Make both
	// objections land on one report: the reporter of ids[0] is the guest.
	guest := queuedTo(w.emails, "erika@example.org", "Our decision on your report")[0].URL
	if !strings.Contains(guest, fmt.Sprintf("/reports/%d/", ids[0])) {
		t.Fatalf("the guest's link isn't on report %d: %s", ids[0], guest)
	}
	w.client.From(guest).PostJSON(guest, map[string]any{"text": "Hiding is not enough, the account should go."}).AssertRedirect(guest)
	w.client.From(author).PostJSON(author, map[string]any{"text": "Mr X was convicted; the note states a fact."}).AssertRedirect(author)
	w.client.From(reporter).PostJSON(reporter, map[string]any{"text": "Hiding is right, but the account should go."}).AssertRedirect(reporter)
	w.client.AssertDatabaseCount("report_objections", 3)

	// The admin keeps the decision against the reporter: the author's
	// objection still waits.
	asAdmin := w.client.ActingAs(&w.admin).From("/admin/reports?status=objected")
	page := asAdmin.Get("/admin/reports?status=objected").AssertProp("counts.objected", 2.0)
	if r := page.Prop[[]map[string]any]("reports"); len(r) != 2 || len(r[0]["objections"].([]any)) != 2 {
		t.Fatalf("the admin page lacks the objections: %v", r)
	}
	asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{"party": "reporter", "outcome": "upheld"}).
		AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("report_objections", db.Values{"report_id": ids[0], "party": "author", "outcome": nil})
	// Reversed on the author's objection: the note shows again, and Jonas's
	// objection to the old decision is superseded by the new one.
	asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{"party": "author", "outcome": "reversed"}).
		AssertRedirect("/admin/reports?status=objected")
	w.client.AssertDatabaseHas("report_objections", db.Values{"report_id": ids[1], "party": "reporter", "outcome": "superseded"})
	asAdmin.Get("/admin/reports?status=objected").AssertProp("counts.objected", 0.0)
	// Jonas may object to the new decision.
	w.client.Get(reporter).AssertProp("decision", "dismissed").AssertProp("canObject", true).AssertProp("previous", "superseded")
	w.client.From(reporter).PostJSON(reporter, map[string]any{"text": "It is plainly defamatory."}).AssertRedirect(reporter)
}

// A decision is the content's: whichever report of a note is decided, and
// whichever objection is reversed, every report of it says the same, and
// the note is hidden exactly when they say "hidden".
func TestEveryReportOfTheSameContentHasOneDecision(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	hidden := func() bool {
		var at *time.Time
		_ = db.From(w.client.Context()).QueryRowContext(w.client.Context(),
			`select note_hidden_at from recommendations where id = $1`, w.recommendation).Scan(&at)
		return at != nil
	}
	statuses := func() []string {
		var out []string
		for _, id := range ids {
			var s string
			_ = db.From(w.client.Context()).QueryRowContext(w.client.Context(), `select status from reports where id = $1`, id).Scan(&s)
			out = append(out, s)
		}
		return out
	}
	w.hide(t, ids[1])
	if got := statuses(); got[0] != "hidden" || got[1] != "hidden" || !hidden() {
		t.Fatalf("after hiding one report: %v, hidden %v", got, hidden())
	}
	// A third report of the hidden note comes in, and is dismissed: the
	// note shows again, and all three reports say so.
	cleo := person(t, w.client, "cleo")
	w.client.ActingAs(&cleo).PostJSON("/reports", map[string]any{"recommendationId": w.recommendation, "reason": "other"}).AssertNoContent()
	ids = w.reports(t)
	w.client.ActingAs(&w.admin).From("/admin/reports").PatchJSON(fmt.Sprintf("/admin/reports/%d", ids[2]), map[string]any{"action": "dismiss"}).
		AssertRedirect("/admin/reports")
	if got := statuses(); got[0] != "dismissed" || got[1] != "dismissed" || got[2] != "dismissed" || hidden() {
		t.Fatalf("after dismissing the third: %v, hidden %v", got, hidden())
	}
	// The admin page says that a decision applies to the others.
	page := w.client.ActingAs(&w.admin).Get("/admin/reports?status=dismissed")
	for _, r := range page.Prop[[]map[string]any]("reports") {
		if r["others"] != 2.0 {
			t.Errorf("report %v: others %v, want 2", r["id"], r["others"])
		}
	}
	// Erika (ids[0]) objects; reversing hides the note for all of them.
	var erika string
	for _, m := range queuedTo(w.emails, "erika@example.org", "Our decision on your report") {
		erika = m.URL
	}
	w.client.From(erika).PostJSON(erika, map[string]any{"text": "It is plainly defamatory."}).AssertRedirect(erika)
	w.client.ActingAs(&w.admin).From("/admin/reports?status=objected").PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[0]), map[string]any{
		"outcome": "reversed", "basis": "law", "ground": moderation.Grounds["law"][0], "statement": "Calls a named person a crook.",
	}).AssertRedirect("/admin/reports?status=objected")
	if got := statuses(); got[0] != "hidden" || got[1] != "hidden" || got[2] != "hidden" || !hidden() {
		t.Fatalf("after reversing: %v, hidden %v", got, hidden())
	}
}

// Reversing a dismissal is a new decision against the author: their
// statement of reasons offers an objection, which is taken.
func TestAReversalCanBeObjectedTo(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	w.client.ActingAs(&w.admin).From("/admin/reports").PatchJSON(fmt.Sprintf("/admin/reports/%d", ids[0]), map[string]any{"action": "dismiss"}).
		AssertRedirect("/admin/reports")
	reporter := queuedTo(w.emails, "jonas@example.com", "Our decision on your report")[0].URL
	w.client.From(reporter).PostJSON(reporter, map[string]any{"text": "It is plainly defamatory."}).AssertRedirect(reporter)
	w.client.ActingAs(&w.admin).From("/admin/reports?status=objected").PatchJSON(fmt.Sprintf("/admin/reports/%d/objection", ids[1]), map[string]any{
		"outcome": "reversed", "basis": "law", "ground": moderation.Grounds["law"][0], "statement": "Calls a named person a crook.",
	}).AssertRedirect("/admin/reports?status=objected")
	statement := queuedTo(w.emails, "mara@example.com", "We hid content of yours")
	if len(statement) != 1 {
		t.Fatalf("statements: %d", len(statement))
	}
	link := statement[0].URL
	w.client.Get(link).AssertProp("decision", "hidden").AssertProp("canObject", true)
	w.client.From(link).PostJSON(link, map[string]any{"text": "Mr X was convicted; the note states a fact."}).AssertRedirect(link)
	w.client.AssertDatabaseHas("report_objections", db.Values{"report_id": ids[1], "party": "author", "decision": 2})
	// The reporter who objected learns the outcome, with a way to object
	// to the new decision too.
	if got := queuedTo(w.emails, "jonas@example.com", "Our decision on your objection"); len(got) != 1 ||
		!strings.Contains(got[0].URL, "/objection/reporter") {
		t.Errorf("the reporter's outcome: %+v", got)
	}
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

// The notice form sends a receipt to any address it is given: that mail
// carries no text the sender chose, not even the page's address.
func TestAGuestsReceiptCarriesNoTextOfTheirs(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	person(t, client, "mara")
	loc := page(client, "/CHEAP-PILLS?CALL-NOW=evil.example#BUY")
	body := notice(loc, "victim@example.org")
	body["explanation"] = "Buy CHEAP-PILLS at evil.example now, this is not spam at all."
	body["name"] = "CHEAP-PILLS-NAME"
	client.PostJSON("/reports", body).AssertNoContent()
	got := queuedTo(emails, "victim@example.org", "")
	if len(got) != 1 {
		t.Fatalf("receipts: %d", len(got))
	}
	if text := fmt.Sprint(got[0]); strings.Contains(text, "CHEAP-PILLS") || strings.Contains(text, "evil.example") {
		t.Errorf("an unverified address gets the sender's text: %q", got[0].Lines)
	}
}

// Mail to an account names the page by its path on NewsGeister only:
// no query, no fragment, whatever host the notice gave.
func TestAnAccountsMailNamesThePathOnly(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	jonas := person(t, client, "jonas")
	body := notice(page(client, "/@mara/recommends?x=CALL-NOW#frag"), "")
	delete(body, "email")
	client.ActingAs(&jonas).PostJSON("/reports", body).AssertNoContent()
	got := queuedTo(emails, "jonas@example.com", "We received your report")
	want := "Where: " + strings.TrimRight(config.From(client.Context()).App.URL, "/") + "/@mara/recommends"
	if len(got) != 1 || !slices.Contains(got[0].Lines, want) {
		t.Fatalf("want %q in %+v", want, got)
	}
}

// Reporter details of a report still open after RetainReports go; the
// overview counts reports open past the target.
func TestOldOpenReportsLoseTheReportersDetails(t *testing.T) {
	w := reportNote(t)
	ids := w.reports(t)
	w.client.Travel(moderation.DecideWithin + domain.Day)
	warnings := w.client.ActingAs(&w.admin).Get("/admin").AssertOK().Prop[[]map[string]any]("warnings")
	found := false
	for _, warning := range warnings {
		if warning["key"] == "reports" && strings.Contains(fmt.Sprint(warning["text"]), "2 of them for more than 7 days") {
			found = true
		}
	}
	if !found {
		t.Errorf("no warning about late reports: %v", warnings)
	}
	w.client.Travel(domain.RetainReports)
	w.client.Command("privacy:prune").AssertSuccessful()
	w.client.AssertDatabaseHas("reports", db.Values{"id": ids[0], "status": "open", "reporter_email": nil, "reporter_name": nil})
}
