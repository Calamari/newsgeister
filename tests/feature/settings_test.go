package feature_test

import (
	"testing"

	"go.laravel.com/auth"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/internal/domain"
	"app/models"
	"app/tests"
)

func settingsForm(user models.User) map[string]any {
	return map[string]any{
		"handle": user.Handle, "email": user.Email, "factsMin": 40, "hypeMax": 60, "aiMax": 90,
		"showWhyEverywhere": false, "summaryLanguage": "de", "summaryLength": "what",
	}
}

func TestSettingsShowTheDefaults(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/settings").AssertOK().AssertInertia("Settings/Show").
		AssertProp("settings.handle", user.Handle).
		AssertProp("settings.email", user.Email).
		AssertProp("settings.factsMin", 30).
		AssertProp("settings.hypeMax", 70).
		AssertProp("settings.aiMax", 85).
		AssertProp("settings.showWhyEverywhere", true).
		AssertProp("settings.summaryLength", "what_and_why").
		AssertProp("plan", "free")
}

func TestSettingsAreSaved(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).PutJSON("/settings", settingsForm(user)).AssertRedirect("/settings")

	saved, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Settings{FactsMin: 40, HypeMax: 60, AIMax: 90, HideWhyOnSmallTiles: true, SummaryLanguage: "de", SummaryLength: "what"}
	if saved.Settings.V != want {
		t.Errorf("saved %+v, want %+v", saved.Settings.V, want)
	}
}

func TestSettingsRejectValuesOutOfRange(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	form := settingsForm(user)
	form["aiMax"] = 101
	form["summaryLanguage"] = "fr"

	client.ActingAs(&user).PutJSON("/settings", form).AssertInvalid("aiMax", "summaryLanguage")
}

func TestANewEmailIsVerifiedAgain(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User)
	form := settingsForm(user)
	form["email"] = "new.address@example.com"

	client.ActingAs(&user).PutJSON("/settings", form).AssertRedirect("/email/verify")

	if sent := emails.Queued[auth.VerificationEmail](); len(sent) != 1 {
		t.Fatalf("queued %d verification emails, want one", len(sent))
	}
	user, _ = model.Find[models.User](client.Context(), user.ID)
	if user.Email != "new.address@example.com" || user.HasVerifiedEmail() {
		t.Errorf("email %q verified %v, want the new address unverified", user.Email, user.HasVerifiedEmail())
	}
}

func TestComingSoonAreasAreCalm(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	for _, path := range []string{"/friends", "/stats", "/agent"} {
		client.ActingAs(&user).Get(path).AssertOK().AssertInertia("ComingSoon")
	}
}
