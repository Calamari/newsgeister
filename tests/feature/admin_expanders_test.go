package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/expanders"
	"app/internal/domain"
	"app/internal/ingest/expand"
	"app/internal/store"
	"app/services"
	"app/tests"
)

// expandedDigest runs a digest site through the pipeline with the worked
// example switched on, so its issue page is stored for dry runs and drafts.
func expandedDigest(t *testing.T, client *laraveltest.Client) (expanderID, digestID int64) {
	t.Helper()
	site := digestSite(t, "")
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	ctx := client.Context()
	setDigest(t, ctx, sourceID)
	expanderID = addExpander(t, ctx, store.ExpanderSettings{Name: "Digest", URLPattern: hostPattern(site), AllowSameSite: true}, expand.Example)
	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()
	if err := db.From(ctx).QueryRowContext(ctx, `select id from items where url like '%/tech/2026-12-11'`).Scan(&digestID); err != nil {
		t.Fatal(err)
	}

	return expanderID, digestID
}

func TestAnAdminCreatesAnExpanderWithTheExampleAsItsFirstDraft(t *testing.T) {
	client := tests.New(t)
	admin := asAdmin(client).From("/admin/expanders")

	admin.PostJSON("/admin/expanders", map[string]any{"name": "TLDR", "url_pattern": "https://"}).AssertInvalid("url_pattern")
	admin.PostJSON("/admin/expanders", map[string]any{"name": "TLDR", "url_pattern": "tldr.tech/tech/"}).
		AssertFlash("toast", "Expander created. Its first draft is the TLDR example: adapt it, try it on a stored page, then switch it on.")

	client.AssertDatabaseHas("expanders", db.Values{"name": "TLDR", "url_pattern": "tldr.tech/tech/", "input": "page", "active_version_id": nil})
	client.AssertDatabaseHas("expander_versions", db.Values{"script": expand.Example, "origin": "admin", "tried_at": nil})

	admin.Get("/admin/expanders").AssertInertiaMatches(func(props *webtest.JSON) {
		props.First("expanders", func(e *webtest.JSON) {
			e.Equals("name", "TLDR").Equals("health", "ok").Equals("activeVersionId", nil).Etc()
		}).Etc()
	})
}

func TestAnAdminTriesAVersionBeforeSwitchingItOn(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	expanderID, digestID := expandedDigest(t, client)
	base := fmt.Sprintf("/admin/expanders/%d", expanderID)
	admin := asAdmin(client).From(base)

	admin.Get(base).AssertInertiaMatches(func(props *webtest.JSON) {
		props.First("pages", func(p *webtest.JSON) { p.Equals("itemId", digestID).Etc() }).
			Equals("assistant", true).Etc()
	})

	admin.PostJSON(base+"/versions", map[string]any{"script": "def expand(page):\n    return page.nothing", "note": "Broken."}).AssertOK()
	var broken int64
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select id from expander_versions where note = 'Broken.'`).Scan(&broken); err != nil {
		t.Fatal(err)
	}
	// A dry run that fails doesn't count as tried.
	admin.PostJSON(base+"/dry-runs", map[string]any{"version": broken, "item": digestID}).AssertRedirect(base)
	client.AssertDatabaseHas("expander_versions", db.Values{"id": broken, "tried_at": nil})
	admin.PostJSON(base+"/versions", map[string]any{"script": "def run(page):\n    return []"}).AssertInvalid("script")
	script := "def expand(page):\n    return [keep(a.attr(\"href\"), title = a.text) for a in page.select(\"article a\")]\n"
	admin.PostJSON(base+"/versions", map[string]any{"script": script, "note": "Keeps every link."}).AssertValid()
	var version int64
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select id from expander_versions where note = $1`, "Keeps every link.").Scan(&version); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("expander_versions", db.Values{"id": version, "note": "Keeps every link.", "tried_at": nil})

	activation := fmt.Sprintf("%s/versions/%d/activation", base, version)
	admin.PostJSON(activation, nil).AssertInvalid("version")

	admin.PostJSON(base+"/dry-runs", map[string]any{"version": version, "item": digestID}).AssertRedirect(base)
	client.AssertDatabaseMissing("expander_versions", db.Values{"id": version, "tried_at": nil})
	// A dry run changes no article.
	client.AssertDatabaseCount("items", 3)

	admin.PostJSON(activation, nil).
		AssertFlash("toast", "Switched on: new digest pages are expanded with this version.")
	client.AssertDatabaseHas("expanders", db.Values{"id": expanderID, "active_version_id": version})
}

func TestADryRunShowsWhatTheScriptKeepsAndDrops(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	expanderID, digestID := expandedDigest(t, client)
	ctx := client.Context()
	summary, err := services.From(ctx).Store.ExpanderSummary(ctx, expanderID)
	if err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/admin/expanders/%d", expanderID)

	run := asAdmin(client).From(base).
		PostJSON(base+"/dry-runs", map[string]any{"version": *summary.ActiveVersionID, "item": digestID}).
		Flash[expanders.DryRun]("dryRun")
	if run.Error != "" || len(run.Kept) != 2 || len(run.Dropped) != 1 {
		t.Fatalf("dry run = %+v, want 2 kept and 1 dropped", run)
	}
	if first := run.Kept[0]; first.Title != "Night buses are coming" || first.Section != "Transport" || !first.Known {
		t.Errorf("first kept = %+v, want the bus story in Transport, known", first)
	}
	if run.Dropped[0].Reason != "sponsor" {
		t.Errorf("dropped = %+v, want the sponsor", run.Dropped[0])
	}
}

func TestTheAssistantWritesADraftThatIsNotSwitchedOn(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	expanderID, digestID := expandedDigest(t, client)
	base := fmt.Sprintf("/admin/expanders/%d", expanderID)
	admin := asAdmin(client).From(base)

	admin.PostJSON(base+"/drafts", map[string]any{"kind": "write", "instruction": "Keep every article.", "items": []int64{}}).
		AssertInvalid("items")
	admin.PostJSON(base+"/drafts", map[string]any{"kind": "write", "instruction": "Keep every article.", "items": []int64{digestID}}).
		AssertFlash("toast", "The assistant is writing a draft. It shows here when it is ready.")
	admin.PostJSON(base+"/drafts", map[string]any{"kind": "write", "items": []int64{digestID}}).AssertInvalid("instruction") // still writing

	client.Command("queue:work --queue=discovery --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("failed_jobs", 0)
	client.AssertDatabaseHas("expander_drafts", db.Values{"expander_id": expanderID, "status": "done", "rounds": 1})
	client.AssertDatabaseHas("expander_versions", db.Values{"expander_id": expanderID, "origin": "assistant"})
	// The draft waits for an admin: the example stays switched on.
	client.AssertDatabaseMissing("expanders", db.Values{"id": expanderID, "active_version_id": nil})
	client.AssertDatabaseCount("expander_versions", 2)

	admin.Get(base).AssertInertiaMatches(func(props *webtest.JSON) {
		props.First("drafts", func(d *webtest.JSON) { d.Equals("status", "done").Etc() }).Etc()
	})
}

func TestAnAdminMarksASourceAsADigest(t *testing.T) {
	client := tests.New(t)
	sourceID := source(t, client, "a")
	path := fmt.Sprintf("/admin/sources/%d", sourceID)

	asAdmin(client).From(path).PatchJSON(path, map[string]any{"is_digest": true}).AssertRedirect(path)
	client.AssertDatabaseHas("sources", db.Values{"id": sourceID, "is_digest": true})
}

func TestThePurgeDeletesOldExpanderRunsButKeepsVersions(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	expanderID, digestID := expandedDigest(t, client)
	ctx := client.Context()
	exec(t, ctx, `insert into item_expansions (item_id, expander_id, outcome, kept, new_items, ran_at)
		values ($1, $2, 'failed', 0, 0, now() - interval '31 days')`, digestID, expanderID)

	client.Command("privacy:prune").AssertSuccessful()

	client.AssertDatabaseCount("item_expansions", 1)
	client.AssertDatabaseHas("item_expansions", db.Values{"item_id": digestID, "outcome": "expanded"})
	client.AssertDatabaseCount("expander_versions", 1)
}

func TestFailedIssuesRunAgainWithAnExpanderForTheFeedEntry(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))
	content := `<content:encoded><![CDATA[<ul><li><a href="/articles/one">Night buses</a></li><li><a href="/articles/two">Spring</a></li></ul>]]></content:encoded>`
	site := digestSite(t, content)
	sourceID := addSource(t, client, site.URL+"/feed.xml")
	ctx := client.Context()
	setDigest(t, ctx, sourceID)
	client.Command("fetcher:run --once").AssertSuccessful()
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseHas("items", db.Values{"url": site.URL + "/tech/2026-12-11", "state": "failed"})

	expanderID := addExpander(t, ctx, store.ExpanderSettings{
		Name: "Feed links", URLPattern: hostPattern(site), Input: domain.InputEntry, AllowSameSite: true,
	}, "def expand(page):\n    return [keep(a.attr(\"href\"), title = a.text) for a in page.select(\"li a\")]\n")
	base := fmt.Sprintf("/admin/expanders/%d", expanderID)
	asAdmin(client).From(base).PostJSON(base+"/runs", nil).
		AssertFlash("toast", "Queued 1 failed page to be expanded again.")
	client.Command("queue:work --queue=default --stop-when-empty").AssertSuccessful()

	client.AssertDatabaseHas("items", db.Values{"url": site.URL + "/tech/2026-12-11", "state": "expanded"})
	client.AssertDatabaseHas("items", db.Values{"canonical_url": site.URL + "/articles/one", "title": "Night buses"})
}
