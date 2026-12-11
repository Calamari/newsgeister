package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/moderation"
	"app/social"
	"app/tests"
)

func TestNotesAndCommentsAreReportedAndHidden(t *testing.T) {
	client := tests.New(t)
	mara, jonas := person(t, client, "mara"), person(t, client, "jonas")
	admin := client.Create(factories.User.State(factories.Admin))
	befriend(t, client, mara, jonas)
	story := readableStory(t, client, mara, "Reported")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Note: "Buy pills at https://spam.example"})
	comment := client.ActingAs(&jonas).PostJSON(fmt.Sprintf("/recommendations/%d/comments", rec.ID), map[string]any{"body": "Rude"}).
		JSON[commentAnswer]().Comment

	// Signed out, on the public page, with a reason.
	client.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "spam", "details": "Pills"}).AssertNoContent()
	client.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "boring"}).AssertInvalid("reason")
	// Comments only by who reads them; never one's own note.
	client.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "commentId": comment.ID, "reason": "harassment"}).AssertNotFound()
	client.ActingAs(&mara).PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "spam"}).AssertNotFound()
	client.ActingAs(&mara).PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "commentId": comment.ID, "reason": "harassment"}).
		AssertNoContent()
	client.AssertDatabaseHas("reports", db.Values{"recommendation_id": rec.ID, "reporter_id": nil, "reason": "spam", "explanation": "Pills"})

	asAdmin := client.ActingAs(&admin).From("/admin/reports")
	page := asAdmin.Get("/admin/reports").AssertOK().AssertInertia("Admin/Reports/Index").AssertProp("counts.open", 2.0)
	reports := page.Prop[[]map[string]any]("reports")
	for _, r := range reports {
		if _, ok := r["reporterId"]; ok {
			t.Error("the admin list shows who reported")
		}
	}
	client.ActingAs(&jonas).Get("/admin/reports").AssertNotFound()

	for _, r := range reports {
		decision := map[string]any{"action": "hide", "basis": "terms", "ground": moderation.Grounds["terms"][0], "statement": "Advertising."}
		if r["kind"] == "comment" {
			decision = map[string]any{"action": "dismiss"}
		} else {
			// Hiding needs the reasons the author is told.
			asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%v", r["id"]), map[string]any{"action": "hide"}).
				AssertInvalid("basis", "ground", "statement")
			asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%v", r["id"]), map[string]any{
				"action": "hide", "basis": "law", "ground": moderation.Grounds["terms"][0], "statement": "x",
			}).AssertInvalid("ground")
		}
		asAdmin.PatchJSON(fmt.Sprintf("/admin/reports/%v", r["id"]), decision).AssertRedirect("/admin/reports")
	}
	cards := client.Get("/@mara/recommends").Prop[[]social.Card]("cards")
	if !cards[0].NoteRemoved || cards[0].Note != "" || cards[0].CanReport {
		t.Errorf("after hiding: %+v", cards[0])
	}
	asAdmin.Get("/admin/reports?status=hidden").AssertProp("counts.hidden", 1.0).AssertProp("counts.dismissed", 1.0)
}

func TestReportsAreRateLimited(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	story := readableStory(t, client, mara, "Often reported")
	rec := recommend(t, client.ActingAs(&mara), recommendBody{ItemID: story, Note: "Note"})
	for range 5 {
		client.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "other"}).AssertNoContent()
	}
	client.PostJSON("/reports", map[string]any{"recommendationId": rec.ID, "reason": "other"}).AssertInvalid("reason")
}

func TestThePlanCommandSetsThePlan(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	client.Command("users:plan @mara paid").AssertSuccessful()
	client.AssertDatabaseHas("users", db.Values{"id": mara.ID, "plan": "paid"})
	client.Command("users:plan mara free").AssertSuccessful()
	client.Command("users:plan mara gold").AssertFailed()
	client.Command("users:plan nobody_here paid").AssertFailed()
}
