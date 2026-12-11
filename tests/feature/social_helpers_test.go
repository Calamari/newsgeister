package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/social"
)

// person is an account with a handle of the test's choosing.
func person(t *testing.T, client *laraveltest.Client, handle string, states ...func(*models.User)) models.User {
	t.Helper()
	states = append([]func(*models.User){func(u *models.User) {
		u.Handle = handle
		u.Email = handle + "@example.com"
	}}, states...)

	return client.Create(factories.User, states...)
}

// paid puts the person on the paid plan by hand (users:plan).
func paid(u *models.User) { u.Plan, u.PlanOverride = "paid", new("paid") }

// befriend makes the two friends directly.
func befriend(t *testing.T, client *laraveltest.Client, a, b models.User) {
	t.Helper()
	for _, pair := range [][2]int64{{a.ID, b.ID}, {b.ID, a.ID}} {
		exec(t, client.Context(), `
			insert into connections (from_user_id, to_user_id, kind, status, created_at, updated_at, accepted_at)
			values ($1, $2, 'friend', 'accepted', now(), now(), now())
			on conflict (from_user_id, to_user_id, kind) do update set status = 'accepted'`, pair[0], pair[1])
	}
}

// readableStory is a story that the person follows the source of.
func readableStory(t *testing.T, client *laraveltest.Client, reader models.User, title string) int64 {
	t.Helper()
	source := streamSource(t, client, title+" Source")
	follow(t, client, reader.ID, source, "filter")

	return addStory(t, client, fixtureStory{Source: source, Title: title, Facts: 80,
		Summaries: map[string]string{"en": "Summary of " + title}})
}

type recommendBody struct {
	ItemID  int64    `json:"itemId"`
	Friends []string `json:"friends"`
	Emails  []string `json:"emails"`
	Note    string   `json:"note"`
	Public  bool     `json:"public"`
}

type recommended struct {
	ID      int64  `json:"id"`
	Public  bool   `json:"public"`
	Message string `json:"message"`
}

func recommend(t *testing.T, as *laraveltest.Client, body recommendBody) recommended {
	t.Helper()

	return as.PostJSON("/recommendations", body).AssertOK().JSON[recommended]()
}

func cardIDs(cards []social.Card) []int64 {
	ids := make([]int64, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}

	return ids
}
