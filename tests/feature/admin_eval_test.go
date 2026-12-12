package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/internal/store"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

// curationClient returns an admin client and the id of a ready, scored item.
func curationClient(t *testing.T) (*laraveltest.Client, *laraveltest.Client, int64) {
	t.Helper()
	client := tests.New(t)
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	var id int64
	if err := db.From(ctx).QueryRowContext(ctx, "select min(id) from items where state = 'ready'").Scan(&id); err != nil {
		t.Fatal(err)
	}

	curator := client.Create(factories.User.State(factories.Admin), func(u *models.User) { u.Handle = "curator" })

	return client, client.ActingAs(&curator), id
}

// entryForm is what the curation form sends: Inertia's form sends every
// field as text.
func entryForm(itemID int64) map[string]any {
	return map[string]any{
		"item_id":        fmt.Sprint(itemID),
		"origin":         "random",
		"facts_density":  "80",
		"facts_sourcing": "60",
		"hype":           "10",
		"ai_likelihood":  "5",
		"ai_disclosed":   "1",
		"type":           "report",
		"labels":         []string{"local", "politics"},
		"notes":          "builder test entry",
	}
}

func TestTheEvalPagesNeedTheAdmin(t *testing.T) {
	client := tests.New(t)

	for _, path := range []string{"/admin/eval", "/admin/eval/items/1", "/admin/eval/entries", "/admin/eval/runs", "/admin/costs"} {
		client.Get(path).AssertRedirect("/login")
	}
	client.PostJSON("/admin/eval/entries", entryForm(1)).AssertUnauthorized()
	reader := client.Create(factories.User)
	client.ActingAs(&reader).PostJSON("/admin/eval/entries", entryForm(1)).AssertNotFound()
}

func TestAnAdminLabelsAnArticleBlindAndThenSeesTheScores(t *testing.T) {
	client, admin, id := curationClient(t)

	client.Attempt(jobs.PickEvalSample{}).AssertSucceeded()
	client.Attempt(jobs.PickEvalSample{}).AssertSucceeded()
	client.AssertDatabaseCount("eval_samples", 2)
	admin.Get("/admin/eval?list=random").AssertOK().AssertInertia("Admin/Eval/Index").
		AssertProp("activeScorer", "laya-multilingual").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("candidates", 2).Etc()
		})
	admin.Get("/admin/eval?list=search&q=article+one").AssertOK().
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("candidates", 1).Etc()
		})

	item := fmt.Sprintf("/admin/eval/items/%d", id)
	admin.Get(item+"?origin=random").AssertOK().AssertInertia("Admin/Eval/Item").
		AssertProp("blind", true).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("item.scores", 0).Etc()
		}).
		AssertProp("origin", "random")
	admin.Get(item+"?blind=0").AssertOK().AssertProp("blind", false).
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("item.scores", 1).Etc()
		})

	admin.WithoutRedirects().PostJSON("/admin/eval/entries", entryForm(id)).AssertRedirectContains(item + "?saved=")
	client.AssertDatabaseHas("eval_entries", db.Values{
		"item_id": id, "origin": "random", "rubric_version": "v1", "labelled_by": "curator", "notes": "builder test entry",
	})

	ctx := client.Context()
	var entryID int64
	var expected string
	if err := db.From(ctx).QueryRowContext(ctx, "select id, expected::text from eval_entries").Scan(&entryID, &expected); err != nil {
		t.Fatal(err)
	}
	want := `{"hype": 10, "type": "report", "labels": ["local", "politics"], "ai_disclosed": true, "ai_likelihood": 5, "facts_density": 80, "facts_sourcing": 60}`
	if expected != want {
		t.Errorf("expected = %s, want %s", expected, want)
	}

	admin.Get(fmt.Sprintf("%s?saved=%d", item, entryID)).AssertOK().AssertProp("blind", false).AssertProp("savedSignals.hype", 10)
	admin.Get("/admin/eval/entries").AssertOK().AssertInertia("Admin/Eval/Entries/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("entries.data", 1).Equals("entries.total", 1).Etc()
		})
	admin.Get(fmt.Sprintf("/admin/eval/entries/%d/edit", entryID)).AssertOK().AssertInertia("Admin/Eval/Entries/Edit")
}

func TestAnEntryWithWrongValuesIsRejected(t *testing.T) {
	client, admin, id := curationClient(t)

	form := entryForm(id)
	form["facts_density"] = "101"
	form["type"] = "poem"
	form["labels"] = []string{"astrology"}
	admin.PostJSON("/admin/eval/entries", form).AssertUnprocessable().
		AssertInvalid("facts_density", "type")

	form = entryForm(id)
	form["labels"] = []string{"astrology"}
	admin.PostJSON("/admin/eval/entries", form).AssertUnprocessable().
		AssertInvalid("labels.0")

	client.AssertDatabaseCount("eval_entries", 0)
}

func TestAnAdminEditsAndDeletesAnEntry(t *testing.T) {
	client, admin, id := curationClient(t)
	admin.PostJSON("/admin/eval/entries", entryForm(id)).AssertOK()

	ctx := client.Context()
	var entryID int64
	if err := db.From(ctx).QueryRowContext(ctx, "select id from eval_entries").Scan(&entryID); err != nil {
		t.Fatal(err)
	}
	entry := fmt.Sprintf("/admin/eval/entries/%d", entryID)

	form := entryForm(id)
	form["hype"] = "70"
	form["ai_disclosed"] = nil
	admin.WithoutRedirects().PutJSON(entry, form).AssertRedirectContains("/admin/eval/entries")
	var hype int
	var disclosed bool
	err := db.From(ctx).QueryRowContext(ctx, "select (expected->>'hype')::int, (expected->>'ai_disclosed')::bool from eval_entries").Scan(&hype, &disclosed)
	if err != nil || hype != 70 || disclosed {
		t.Errorf("hype %d, disclosed %v (%v); want 70 and false", hype, disclosed, err)
	}

	admin.WithoutRedirects().Delete(entry).AssertRedirectContains("/admin/eval/entries")
	client.AssertDatabaseCount("eval_entries", 0)
	admin.Get(entry + "/edit").AssertNotFound()
}

func TestAnEvalRunScoresTheEntriesAndShowsItsMetrics(t *testing.T) {
	client, admin, id := curationClient(t)
	client.Command("eval:run --split all").AssertSuccessful().AssertErrorOutputContains("No eval entries")
	client.AssertDatabaseCount("eval_runs", 0)
	for range 3 {
		admin.PostJSON("/admin/eval/entries", entryForm(id)).AssertOK()
	}

	client.Command("eval:run --scorer laya-multilingual --split all").AssertSuccessful().AssertOutputContains("facts_density")

	client.AssertDatabaseHas("eval_runs", db.Values{"task": "signals", "scorer": "laya-multilingual", "split": "all", "entries": 3, "errors": 0})
	client.AssertDatabaseCount("eval_results", 3)
	client.AssertDatabaseHas("ai_calls", db.Values{"task": "eval_signals"})

	admin.Get("/admin/eval/runs").AssertOK().AssertInertia("Admin/Eval/Runs/Index").
		AssertInertiaMatches(func(props *webtest.JSON) {
			props.Count("runs", 1).Etc()
		})
	admin.Get("/admin/costs").AssertOK().AssertInertia("Admin/Costs/Index")

	client.Command("eval:run --split nonsense").AssertFailed()
}

func TestPagedEvalEntriesCountEveryMatch(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	for range 3 {
		if _, err := db.From(ctx).ExecContext(ctx, `
			insert into eval_entries (title, content_snapshot, expected, rubric_version, split, origin, created_at, updated_at)
			values ('t', 'c', '{}', 'v1', 'dev', 'manual', now(), now())`); err != nil {
			t.Fatal(err)
		}
	}

	entries, total, err := services.From(ctx).Store.PageEvalEntries(ctx, store.EntryFilter{Split: "dev"}, 2, 2)

	if err != nil || len(entries) != 1 || total != 3 {
		t.Errorf("page = %d entries of %d, %v; want the last 1 of 3", len(entries), total, err)
	}
}

// A failed call without tokens cost nothing: only calls that used tokens
// without a known price make the page say some calls have no price.
func TestCallsWithoutTokensDontCountAsUnpriced(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	call := func(model string, tokens any, cost any, errMsg any) {
		t.Helper()
		if _, err := db.Exec(ctx, `
			insert into ai_calls (task, provider, model, input_tokens, output_tokens, cost, latency_ms, error, at)
			values ('signals', 'anthropic', $1, $2, $2, $3, 10, $4, now())`, model, tokens, cost, errMsg); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		Model    string   `json:"model"`
		Cost     *float64 `json:"cost"`
		Unpriced int64    `json:"unpriced"`
		Errors   int64    `json:"errors"`
	}
	costs := func() map[string]row {
		t.Helper()
		rows := map[string]row{}
		for _, r := range asAdmin(client).Get("/admin/costs").AssertOK().Prop[[]row]("rows") {
			rows[r.Model] = r
		}
		return rows
	}

	call("made-up-model", nil, nil, "anthropic: HTTP 404: the model is unavailable: model: made-up-model")
	call("made-up-model", nil, nil, "anthropic: HTTP 404: the model is unavailable: model: made-up-model")
	call("claude-sonnet-5-5", 100, 0.002, nil)
	rows := costs()
	if r := rows["made-up-model"]; r.Cost == nil || *r.Cost != 0 || r.Unpriced != 0 || r.Errors != 2 {
		t.Errorf("failed calls without tokens: %+v, want $0 and none unpriced", r)
	}
	if r := rows["claude-sonnet-5-5"]; r.Cost == nil || r.Unpriced != 0 {
		t.Errorf("priced calls: %+v", r)
	}

	// A call that used tokens of a model without a price is unpriced, also
	// when it failed (an answer cut off at max_tokens).
	call("unpriced-model", 100, nil, "the answer was cut off at max_tokens")
	if r := costs()["unpriced-model"]; r.Cost != nil || r.Unpriced != 1 {
		t.Errorf("a call with tokens and no price: %+v, want it unpriced", r)
	}
}
