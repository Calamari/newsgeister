package feature_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/internal/store"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

func TestTheSeedLabelsHaveGermanTitlesAndDescriptions(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	st := services.From(ctx).Store

	de, err := st.LabelTitles(ctx, "de")
	if err != nil {
		t.Fatal(err)
	}
	en, err := st.LabelTitles(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	if de["funding_announcement"] != "Finanzierungsrunde" || en["funding_announcement"] != "Funding announcement" || en["press_release"] != "Press release" {
		t.Errorf("titles: de %v, en %v", de, en)
	}
	missing, err := st.UntranslatedLabels(ctx, []string{"de"})
	if err != nil || len(missing) != 0 {
		t.Errorf("untranslated seed labels %v (%v)", missing, err)
	}
}

func nightBus(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	var id int64
	err := db.From(ctx).QueryRowContext(ctx, `insert into labels (key, title, description, created_at)
		values ('night_bus', 'Night bus', 'The article is about night buses.', now()) returning id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}

	return id
}

func TestTheDailyRunTranslatesLabelsAndLeavesAnAdminsTranslationAlone(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	id := nightBus(t, ctx)

	n, err := jobs.TranslateLabels(ctx)
	if err != nil || n != 1 {
		t.Fatalf("queued %d (%v)", n, err)
	}
	client.AssertDatabaseHas("label_translations", db.Values{"label_id": id, "language": "de",
		"title": "[de] Night bus", "description": "[de] The article is about night buses.", "written_by": "fake"})
	if n, _ := jobs.TranslateLabels(ctx); n != 0 {
		t.Errorf("queued %d labels again", n)
	}

	st := services.From(ctx).Store
	admin := store.LabelText{Language: "de", Title: "Nachtbus", Description: "Der Artikel handelt von Nachtbussen.", WrittenBy: store.WrittenByAdmin}
	if saved, err := st.SaveLabelTranslation(ctx, id, admin, ""); !saved || err != nil {
		t.Fatalf("admin's translation: %v %v", saved, err)
	}
	model := store.LabelText{Language: "de", Title: "Nachtbusse", Description: "…", WrittenBy: "fake"}
	if saved, err := st.SaveLabelTranslation(ctx, id, model, ""); saved || err != nil {
		t.Errorf("the model overwrote the admin's translation: %v %v", saved, err)
	}
	client.AssertDatabaseHas("label_translations", db.Values{"label_id": id, "language": "de", "title": "Nachtbus", "written_by": "admin"})

	// A translation of a title that has changed meanwhile is dropped.
	stale := store.LabelText{Language: "fr", Title: "Bus de nuit", Description: "…", WrittenBy: "fake"}
	if saved, err := st.SaveLabelTranslation(ctx, id, stale, "Old title"); saved || err != nil {
		t.Errorf("a translation of an old title was saved: %v %v", saved, err)
	}
}

func TestAdminsCorrectLabelTextsInEachLanguage(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	id := nightBus(t, ctx)
	if _, err := jobs.TranslateLabels(ctx); err != nil {
		t.Fatal(err)
	}
	user := client.Create(factories.User)
	admin := client.Create(factories.User, func(u *models.User) { u.IsAdmin = true })
	texts := func(language string) string { return fmt.Sprintf("/admin/labels/%d/texts/%s", id, language) }

	client.ActingAs(&user).PutJSON(texts("de"), map[string]any{"title": "Nachtbus", "description": "x"}).AssertNotFound()
	page := client.ActingAs(&admin).Get(fmt.Sprintf("/admin/labels/%d", id)).AssertOK().AssertInertia("Admin/Labels/Show")
	shown := page.Prop[[]store.LabelText]("texts")
	if len(shown) != 2 || shown[0].Language != "en" || shown[0].Title != "Night bus" || shown[1].Title != "[de] Night bus" || shown[1].WrittenBy != "fake" {
		t.Errorf("texts %+v", shown)
	}

	operator := client.ActingAs(&admin).From(fmt.Sprintf("/admin/labels/%d", id))
	operator.PutJSON(texts("fr"), map[string]any{"title": "Bus de nuit", "description": "x"}).AssertNotFound()
	operator.PutJSON(texts("de"), map[string]any{"title": "Nachtbus", "description": ""}).AssertInvalid("description")
	operator.PutJSON(texts("de"), map[string]any{"title": "Mehr auf https://spam.example", "description": "x"}).AssertInvalid("title")
	operator.PutJSON(texts("de"), map[string]any{"title": "Nachtbus", "description": "Der Artikel handelt von Nachtbussen."}).AssertRedirectBack()
	client.AssertDatabaseHas("label_translations", db.Values{"label_id": id, "language": "de", "title": "Nachtbus", "written_by": "admin"})

	// A new English title keeps the admin's translation.
	operator.PutJSON(texts("en"), map[string]any{"title": "Night buses", "description": "ignored"}).AssertRedirectBack()
	client.AssertDatabaseHas("labels", db.Values{"id": id, "title": "Night buses", "description": "The article is about night buses."})
	client.AssertDatabaseHas("label_translations", db.Values{"label_id": id, "language": "de", "title": "Nachtbus"})

	// Translating again replaces it with the model's, of the new title.
	operator.DeleteJSON(texts("de"), nil).AssertRedirectBack()
	client.AssertDatabaseHas("label_translations", db.Values{"label_id": id, "language": "de", "title": "[de] Night buses", "written_by": "fake"})
	operator.DeleteJSON(texts("en"), nil).AssertNotFound()
}

func TestAMachineTranslationFollowsANewEnglishTitle(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	id := nightBus(t, ctx)
	if _, err := jobs.TranslateLabels(ctx); err != nil {
		t.Fatal(err)
	}
	admin := client.Create(factories.User, func(u *models.User) { u.IsAdmin = true })
	client.ActingAs(&admin).From("/admin/labels").
		PutJSON(fmt.Sprintf("/admin/labels/%d/texts/en", id), map[string]any{"title": "Late-night bus"}).AssertRedirectBack()
	client.AssertDatabaseHas("label_translations", db.Values{"label_id": id, "language": "de", "title": "[de] Late-night bus"})
}

func TestReadersSeeLabelTitlesInTheirLanguage(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	nightBus(t, ctx)
	user := client.Create(factories.User)
	loop := streamSource(t, client, "LifeLoop")
	follow(t, client, user.ID, loop, "filter")
	addStory(t, client, fixtureStory{Source: loop, Title: "Startup raises money for night buses", Facts: 60, Hype: 10, AI: 5,
		Labels: []string{"funding_announcement", "night_bus"}})
	exec(t, ctx, `insert into rules (user_id, name, dsl, enabled, created_at, updated_at) values ($1, 'No funding', $2, true, now(), now())`, user.ID,
		`{"version":1,"name":"No funding","enabled":true,"when":{"label":"funding_announcement"},"scope":{"sources":"any"},"action":{"type":"downrank","factor":0.5}}`)

	german := client.ActingAs(&user).WithHeader("Accept-Language", "de")
	stories := streamOf(t, german, "/stream")
	if len(stories) != 1 || strings.Join(stories[0].LabelTitles, ", ") != "Finanzierungsrunde, Night bus" {
		t.Errorf("German chips %+v", stories)
	}
	english := streamOf(t, client.ActingAs(&user).WithHeader("Accept-Language", "en"), "/stream")
	if len(english) != 1 || strings.Join(english[0].LabelTitles, ", ") != "Funding announcement, Night bus" {
		t.Errorf("English chips %+v", english)
	}

	rows := german.Get("/rules").AssertOK().Prop[[]struct {
		Explanation string `json:"explanation"`
	}]("rules")
	if len(rows) != 1 || !strings.Contains(rows[0].Explanation, "„Finanzierungsrunde“") {
		t.Errorf("German rule %+v", rows)
	}
}
