package feature_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/internal/ai/decide"
	"app/internal/ai/enrich"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

func cryptoRule(labels ...map[string]any) map[string]any {
	conditions := []any{}
	for _, l := range labels {
		conditions = append(conditions, map[string]any{"label": l["key"]})
	}
	return map[string]any{
		"kind": "rule",
		"rule": map[string]any{
			"version": 1, "name": "Turn down crypto hype", "enabled": true,
			"when": map[string]any{"any": conditions}, "scope": map[string]any{"sources": "any"},
			"action": map[string]any{"type": "downrank", "factor": 0.3},
		},
		"new_labels": labels,
	}
}

var cryptoHype = map[string]any{"key": "crypto_hype", "description": "The article promotes a cryptocurrency or token with hype."}

func TestARuleWithANewLabelCreatesItAndChecksTheLastWeek(t *testing.T) {
	claude := newFakeClaude(t,
		reply(claudeMessage("tool_use", toolUse("t1", "propose_rules", map[string]any{"proposals": []any{cryptoRule(cryptoHype)}}))),
		reply(claudeMessage("end_turn", textBlock("A new label fits this best."))),
	)
	client := tests.New(t, claude.env())
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	coin := addStory(t, client, fixtureStory{Source: loop, Title: "Crypto hype: a token to the moon", Facts: 60, Hype: 40, AI: 5, Feed: "Pure hype for a crypto token."})
	plain := addStory(t, client, fixtureStory{Source: loop, Title: "Tram works", Facts: 60, Hype: 10, AI: 5, Age: 2 * time.Hour})
	old := addStory(t, client, fixtureStory{Source: loop, Title: "Old crypto hype", Facts: 60, Hype: 40, AI: 5, Age: 8 * 24 * time.Hour})
	reader := client.ActingAs(&user)

	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"item": coin, "text": "No crypto hype please."}).
		AssertRedirectContains("/agent?conversation=")
	answer := latestConversation(t, client, reader, user.ID).Messages[1]
	if len(answer.Proposals) != 1 || !strings.Contains(answer.Proposals[0].Effect, "“Crypto hype” is new") {
		t.Fatalf("proposals %+v", answer.Proposals)
	}
	client.AssertDatabaseMissing("labels", db.Values{"key": "crypto_hype"})

	reader.From("/agent").PostJSON("/agent/applications", map[string]any{"message": answer.ID, "proposal": 0}).AssertRedirectBack()
	client.AssertDatabaseHas("labels", db.Values{"key": "crypto_hype", "created_by": user.ID, "active": true, "rubric": false,
		"backfill_total": 2, "backfill_done": 2})
	client.AssertDatabaseCount("label_requests", 1)
	// Without a title from the agent, the key gives one; the translation
	// job writes the other languages.
	client.AssertDatabaseHas("labels", db.Values{"key": "crypto_hype", "title": "Crypto hype"})
	client.AssertDatabaseHas("label_translations", db.Values{"language": "de", "title": "[de] Crypto hype", "written_by": "fake"})
	ctx := client.Context()
	labelled := func(id int64) bool {
		var has bool
		_ = db.From(ctx).QueryRowContext(ctx, `select coalesce('crypto_hype' = any(trusted_labels), false) from item_enrichments where item_id = $1`, id).Scan(&has)
		return has
	}
	if !labelled(coin) || labelled(plain) || labelled(old) {
		t.Errorf("labelled: coin %v, plain %v, old %v", labelled(coin), labelled(plain), labelled(old))
	}
	client.AssertDatabaseHas("item_labels", db.Values{"item_id": plain, "labeller": "llm-haiku"})
	client.AssertDatabaseMissing("item_labels", db.Values{"item_id": old})

	stories := streamOf(t, reader, "/stream")
	if stories[len(stories)-1].ID != coin || !strings.Contains(stories[len(stories)-1].Why, "Turn down crypto hype") {
		t.Errorf("stream %+v", stories)
	}
	if !slicesContains(stories[len(stories)-1].Labels, "crypto_hype") {
		t.Errorf("chips %v", stories[len(stories)-1].Labels)
	}
}

func slicesContains(list []string, s string) bool {
	for _, l := range list {
		if l == s {
			return true
		}
	}
	return false
}

func TestNewLabelsAreLimitedPerPersonAndDay(t *testing.T) {
	var refused bool
	claude := newFakeClaude(t,
		reply(claudeMessage("tool_use", toolUse("t1", "propose_rules", map[string]any{"proposals": []any{
			cryptoRule(cryptoHype, map[string]any{"key": "nft_drop", "description": "The article promotes an NFT sale."}),
		}}))),
		func(request string) any {
			refused = strings.Contains(request, "Your rules can add at most 1 new labels a day")
			return claudeMessage("end_turn", textBlock("No new labels can be added right now."))
		},
	)
	client := tests.New(t, claude.env("LABELS_PER_DAY", "1"))
	user := client.Create(factories.User)
	reader := client.ActingAs(&user)
	reader.From("/agent").PostJSON("/agent/messages", map[string]any{"text": "No crypto."}).AssertRedirectContains("/agent?conversation=")
	if !refused || len(latestConversation(t, client, reader, user.ID).Messages[1].Proposals) != 0 {
		t.Error("two new labels were accepted with a limit of one")
	}
	client.AssertDatabaseCount("labels", 15)
}

func TestNewStoriesGetTheirLabelsFromTheLabellerInAJobOfTheirOwn(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"ANTHROPIC_API_KEY": "test-key"}))
	exec(t, client.Context(), `insert into labels (key, description, created_at) values ('night_bus', 'The article is about night buses.', now())`)
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	var titles string
	err := db.From(ctx).QueryRowContext(ctx, `
		select coalesce(string_agg(i.title, '|'), '') from items i join item_enrichments e on e.item_id = i.id
		where 'night_bus' = any(e.trusted_labels)`).Scan(&titles)
	if err != nil || !strings.Contains(titles, "Article one") || strings.Contains(titles, "Article two") {
		t.Fatalf("labelled %q, %v", titles, err)
	}
	var unlabelled int
	_ = db.From(ctx).QueryRowContext(ctx, `select count(*) from items i left join item_enrichments e on e.item_id = i.id
		where i.state = 'ready' and e.labels_checked is null`).Scan(&unlabelled)
	if unlabelled != 0 {
		t.Errorf("%d ready items without labels", unlabelled)
	}
	client.AssertDatabaseHas("ai_calls", db.Values{"task": "labels"})
}

// failingLabeller is a language model labeller whose every call fails.
type failingLabeller struct{}

func (failingLabeller) Name() string { return "llm-haiku" }

func (failingLabeller) Decide(context.Context, string, []decide.Question) (decide.Decision, error) {
	return decide.Decision{}, errors.New("labeller down")
}

func TestALabellingFailureNeverHoldsUpOrFailsAStory(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"ANTHROPIC_API_KEY": "test-key"}))
	services.From(client.Context()).Enricher.Labeller = failingLabeller{}
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	var states string
	_ = db.From(ctx).QueryRowContext(ctx, `select string_agg(state, ' ' order by id) from items`).Scan(&states)
	// The third article repeats the first: dedup's job, not labelling's.
	if states != "ready ready duplicate" {
		t.Errorf("states %q", states)
	}
	// The scorer's rubric labels are there; the labeller's are not yet.
	client.AssertDatabaseHas("item_labels", db.Values{"labeller": "llm-sonnet"})
	client.AssertDatabaseMissing("item_labels", db.Values{"labeller": "llm-haiku"})
}

func TestWithoutALabellerLabelRulesWaitAndNoStoryGetsLabels(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	story := addStory(t, client, fixtureStory{Source: loop, Title: "Ten habits", Facts: 30, Hype: 74, AI: 5, Labels: []string{"listicle"}})
	reader := client.ActingAs(&user)

	topic := quickAnswer(t, client, reader, user.ID, story, "topic")
	p := topic.Proposals[proposalTitled(t, topic, "Turn down listicle")]
	if !strings.Contains(p.Effect, "Waits for labelling") {
		t.Errorf("effect %q", p.Effect)
	}
	client.AssertDatabaseCount("item_labels", 0)
}

func TestAdminsReviewLabelsWithoutSeeingWhoAskedForThem(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	admin := client.Create(factories.User, func(u *models.User) { u.IsAdmin = true })
	ctx := client.Context()
	var crypto, coins int64
	_ = db.From(ctx).QueryRowContext(ctx, `insert into labels (key, description, created_by, created_at) values ('crypto_hype', 'Crypto hype.', $1, now()) returning id`, user.ID).Scan(&crypto)
	_ = db.From(ctx).QueryRowContext(ctx, `insert into labels (key, description, created_by, created_at) values ('coin_hype', 'Coin hype.', $1, now()) returning id`, user.ID).Scan(&coins)
	exec(t, ctx, `insert into label_requests (label_id, user_id, created_at) values ($1, $2, now())`, coins, user.ID)
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'No coins', $2, true, now(), now())`, user.ID,
		`{"version":1,"name":"No coins","enabled":true,"when":{"label":"coin_hype"},"scope":{"sources":"any"},"action":{"type":"hide"}}`)

	client.ActingAs(&user).Get("/admin/labels").AssertNotFound()
	page := client.ActingAs(&admin).Get("/admin/labels").AssertOK().AssertInertia("Admin/Labels/Index").
		AssertDontSee(user.Handle).AssertDontSee("createdBy")
	labels := page.Prop[[]struct {
		Key    string `json:"key"`
		People int    `json:"people"`
		Rules  int    `json:"rules"`
	}]("labels")
	for _, l := range labels {
		if l.Key == "coin_hype" && (l.People != 1 || l.Rules != 1) {
			t.Errorf("coin_hype: %+v", l)
		}
	}

	operator := client.ActingAs(&admin).From("/admin/labels")
	operator.PostJSON(fmt.Sprintf("/admin/labels/%d/merges", coins), map[string]any{"into": "crypto_hype"}).AssertRedirectBack()
	client.AssertDatabaseHas("labels", db.Values{"id": coins, "active": false, "merged_into": crypto})
	client.AssertDatabaseHas("label_requests", db.Values{"label_id": crypto, "user_id": user.ID})
	var dsl string
	_ = db.From(ctx).QueryRowContext(ctx, `select dsl::text from rules`).Scan(&dsl)
	if !strings.Contains(dsl, `"label": "crypto_hype"`) {
		t.Errorf("rule after the merge: %s", dsl)
	}
	operator.PatchJSON(fmt.Sprintf("/admin/labels/%d", crypto), map[string]any{"active": false}).AssertRedirectBack()
	client.AssertDatabaseHas("labels", db.Values{"id": crypto, "active": false})
}

func TestTheLabellerAsksOnlyTheLabelsTheScorerDidntAnswer(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"ANTHROPIC_API_KEY": "test-key"}))
	exec(t, client.Context(), `insert into labels (key, description, created_at) values ('night_bus', 'The article is about night buses.', now())`)
	site := newsSite(t)
	addSource(t, client, site.URL+"/feed.xml")
	client.Command("fetcher:run --once").AssertSuccessful()

	ctx := client.Context()
	rows, err := db.From(ctx).QueryContext(ctx, `
		select labeller, cardinality(checked), 'night_bus' = any(checked) from item_labels
		where item_id = (select min(id) from items where state = 'ready') order by labeller`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var answers []string
	for rows.Next() {
		var labeller string
		var n int
		var night bool
		if err := rows.Scan(&labeller, &n, &night); err != nil {
			t.Fatal(err)
		}
		answers = append(answers, fmt.Sprintf("%s:%d:%v", labeller, n, night))
	}
	// The scorer answered the rubric's 15 labels, the labeller only the new
	// one; together they are the story's trusted labels.
	if strings.Join(answers, " ") != "llm-haiku:1:true llm-sonnet:15:false" {
		t.Errorf("answers %v", answers)
	}
	var checked int
	_ = db.From(ctx).QueryRowContext(ctx, `select cardinality(labels_checked) from item_enrichments
		where item_id = (select min(id) from items where state = 'ready')`).Scan(&checked)
	if checked != 16 {
		t.Errorf("%d labels checked, want 16", checked)
	}
}

func TestAMergeLastsThroughRelabellingAndLaterMerges(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	admin := client.Create(factories.User, func(u *models.User) { u.IsAdmin = true })
	ctx := client.Context()
	st := services.From(ctx).Store
	label := func(key string) int64 {
		var id int64
		if err := db.From(ctx).QueryRowContext(ctx, `insert into labels (key, description, created_at) values ($1::text, $1::text, now()) returning id`, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	coins, _, tokens := label("coin_hype"), label("crypto_hype"), label("token_hype")
	loop := streamSource(t, client, "CoinLoop")
	follow(t, client, user.ID, loop, "filter")
	early := addStory(t, client, fixtureStory{Source: loop, Title: "Coin to the moon", Facts: 50, Hype: 20})
	late := addStory(t, client, fixtureStory{Source: loop, Title: "Another coin soars", Facts: 50, Hype: 20})
	addStory(t, client, fixtureStory{Source: loop, Title: "Council budget", Facts: 50, Hype: 20})
	answer := func(id int64, labels, checked []string) {
		t.Helper()
		err := st.SaveLabels(ctx, id, enrich.Labels{Labeller: "llm-haiku", Trusted: true, Labels: labels, Checked: checked})
		if err != nil {
			t.Fatal(err)
		}
		if err := jobs.LabelsChanged(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	answer(early, []string{"coin_hype"}, []string{"coin_hype", "crypto_hype", "token_hype"})
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'No coins', $2, true, now(), now())`, user.ID,
		`{"version":1,"name":"No coins","enabled":true,"when":{"label":"coin_hype"},"scope":{"sources":"any"},"action":{"type":"hide"}}`)
	reader := client.ActingAs(&user)
	titles := func() string {
		t.Helper()
		var shown []string
		for _, s := range streamOf(t, reader, "/stream") {
			shown = append(shown, s.Title)
		}
		slices.Sort(shown)
		return strings.Join(shown, "|")
	}
	if got := titles(); got != "Another coin soars|Council budget" {
		t.Fatalf("before the merge: %s", got)
	}

	operator := client.ActingAs(&admin).From("/admin/labels")
	operator.PostJSON(fmt.Sprintf("/admin/labels/%d/merges", coins), map[string]any{"into": "crypto_hype"}).AssertRedirectBack()
	// The labeller answers another question about the early story, and a
	// call asked before the merge answers for the merged label.
	answer(early, []string{}, []string{"fresh_label"})
	answer(late, []string{"coin_hype"}, []string{"coin_hype"})
	if got := titles(); got != "Council budget" {
		t.Errorf("after the merge and relabelling: %s", got)
	}
	client.AssertDatabaseMissing("item_labels", db.Values{"item_id": early, "labels": "{coin_hype}"})

	// A later merge takes the earlier one along.
	operator.PostJSON(fmt.Sprintf("/admin/labels/%d/merges", coins), map[string]any{"into": "token_hype"}).AssertInvalid("into")
	var crypto int64
	_ = db.From(ctx).QueryRowContext(ctx, `select id from labels where key = 'crypto_hype'`).Scan(&crypto)
	operator.PostJSON(fmt.Sprintf("/admin/labels/%d/merges", crypto), map[string]any{"into": "token_hype"}).AssertRedirectBack()
	client.AssertDatabaseHas("labels", db.Values{"id": coins, "merged_into": tokens})
	answer(early, []string{}, []string{"other_label"})
	if got := titles(); got != "Council budget" {
		t.Errorf("after the second merge: %s", got)
	}
	var trusted string
	_ = db.From(ctx).QueryRowContext(ctx, `select array_to_string(trusted_labels, ',') from item_enrichments where item_id = $1`, early).Scan(&trusted)
	if trusted != "token_hype" {
		t.Errorf("early story's labels: %s", trusted)
	}
}

func TestYourRulesShowLabelWorkAndARuleOnALabelTurnedOffMatchesNothing(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"ANTHROPIC_API_KEY": "test-key"}))
	user := client.Create(factories.User)
	admin := client.Create(factories.User, func(u *models.User) { u.IsAdmin = true })
	ctx := client.Context()
	var coins int64
	_ = db.From(ctx).QueryRowContext(ctx, `insert into labels (key, description, created_at, backfill_total, backfill_done, backfill_started_at)
		values ('coin_hype', 'Coin hype.', now(), 40, 15, now()) returning id`).Scan(&coins)
	loop := streamSource(t, client, "CoinLoop")
	follow(t, client, user.ID, loop, "filter")
	addStory(t, client, fixtureStory{Source: loop, Title: "Coin to the moon", Facts: 50, Hype: 20, Labels: []string{"coin_hype"}})
	addStory(t, client, fixtureStory{Source: loop, Title: "Council budget", Facts: 50, Hype: 20})
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'No coins', $2, true, now(), now())`, user.ID,
		`{"version":1,"name":"No coins","enabled":true,"when":{"label":"coin_hype"},"scope":{"sources":"any"},"action":{"type":"hide"}}`)
	reader := client.ActingAs(&user)
	status := func() string {
		t.Helper()
		rows := reader.Get("/rules").AssertOK().Prop[[]struct {
			Status string `json:"status"`
		}]("rules")
		if len(rows) != 1 {
			t.Fatalf("rules %+v", rows)
		}
		return rows[0].Status
	}
	if got := status(); got != "checking the last 7 days: 15 of 40 stories" {
		t.Errorf("status while checking: %q", got)
	}
	if got := len(streamOf(t, reader, "/stream")); got != 1 {
		t.Errorf("%d stories with the rule on", got)
	}

	client.ActingAs(&admin).From("/admin/labels").PatchJSON(fmt.Sprintf("/admin/labels/%d", coins), map[string]any{"active": false}).AssertRedirectBack()
	if got := status(); got != "label “Coin hype” turned off: matches nothing until it is back on" {
		t.Errorf("status with the label off: %q", got)
	}
	if got := len(streamOf(t, reader, "/stream")); got != 2 {
		t.Errorf("%d stories with the label off", got)
	}
	counts := reader.Get("/rules").AssertOK().LoadDeferredProps().Prop[map[string]any]("ruleCounts")
	if len(counts) != 0 {
		t.Errorf("counts for a rule that matches nothing: %v", counts)
	}
}

func TestAdminsListTheArticlesWithALabelAPageAtATime(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	ctx := client.Context()
	var crypto, coins int64
	if err := db.From(ctx).QueryRowContext(ctx, `insert into labels (key, description, created_at) values ('crypto_hype', 'Crypto hype.', now()) returning id`).Scan(&crypto); err != nil {
		t.Fatal(err)
	}
	if err := db.From(ctx).QueryRowContext(ctx, `insert into labels (key, description, active, merged_into, created_at) values ('coin_hype', 'Coin hype.', false, $1, now()) returning id`, crypto).Scan(&coins); err != nil {
		t.Fatal(err)
	}
	var hyped []int64
	for i := range 52 {
		hyped = append(hyped, addStory(t, client, fixtureStory{Source: loop, Title: fmt.Sprintf("Token %d to the moon", i), Facts: 60, Hype: 40, AI: 5, Age: time.Duration(i+1) * time.Hour}))
	}
	plain := addStory(t, client, fixtureStory{Source: loop, Title: "Tram works", Facts: 60, Hype: 10, AI: 5})
	exec(t, ctx, `update item_enrichments set trusted_labels = array['crypto_hype', 'local'] where item_id = any($1)`, hyped)
	exec(t, ctx, `update item_enrichments set trusted_labels = array['local'] where item_id = $1`, plain)

	client.ActingAs(&user).Get(fmt.Sprintf("/admin/labels/%d", crypto)).AssertNotFound()
	admin := asAdmin(client)
	type page struct {
		Data []struct {
			ID     int64  `json:"id"`
			Title  string `json:"title"`
			Source string `json:"source"`
		} `json:"data"`
		Total    int `json:"total"`
		LastPage int `json:"last_page"`
	}

	first := admin.Get(fmt.Sprintf("/admin/labels/%d", crypto)).AssertOK().AssertInertia("Admin/Labels/Show").
		AssertProp("label.key", "crypto_hype").Prop[page]("articles")
	if first.Total != 52 || first.LastPage != 2 || len(first.Data) != 50 {
		t.Fatalf("first page: %d of %d on %d pages", len(first.Data), first.Total, first.LastPage)
	}
	if first.Data[0].ID != hyped[0] || first.Data[0].Source != "LifeLoop" {
		t.Errorf("newest first, with its source: %+v", first.Data[0])
	}
	second := admin.Get(fmt.Sprintf("/admin/labels/%d?page=2", crypto)).AssertOK().Prop[page]("articles")
	if len(second.Data) != 2 || second.Data[1].ID != hyped[51] {
		t.Errorf("second page: %+v", second.Data)
	}
	for _, a := range append(first.Data, second.Data...) {
		if a.ID == plain {
			t.Errorf("%q has no crypto_hype label", a.Title)
		}
	}

	merged := admin.Get(fmt.Sprintf("/admin/labels/%d", coins)).AssertOK().AssertProp("mergedIntoId", crypto).Prop[page]("articles")
	if merged.Total != 0 {
		t.Errorf("a merged label's articles moved: %d", merged.Total)
	}
	past := admin.Get(fmt.Sprintf("/admin/labels/%d?page=9", crypto)).AssertOK().Prop[page]("articles")
	if len(past.Data) != 0 || past.Total != 52 {
		t.Errorf("past the last page: %d of %d", len(past.Data), past.Total)
	}
	admin.Get("/admin/labels/999999").AssertNotFound()
	admin.Get("/admin/labels/crypto").AssertNotFound()
}
