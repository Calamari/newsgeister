package feature_test

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/accounts"
	"app/database/factories"
	"app/internal/domain"
	"app/models"
	"app/tests"
)

func settingsForm(user models.User) map[string]any {
	return map[string]any{
		"handle": user.Handle, "factsMin": 40, "hypeMax": 60, "aiMax": 90,
		"showWhyEverywhere": false, "summaryLanguage": "de", "summaryLength": "what",
	}
}

func TestSettingsShowTheDefaults(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/settings").AssertOK().AssertInertia("Settings/Show").
		AssertProp("settings.handle", user.Handle).
		AssertProp("email", user.Email).
		AssertProp("emailCheck.password", true).
		AssertProp("settings.factsMin", 30).
		AssertProp("settings.hypeMax", 70).
		AssertProp("settings.aiMax", 85).
		AssertProp("settings.showWhyEverywhere", true).
		AssertProp("settings.summaryLength", "what").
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
	// "What and why" is coming once there are "why" summaries.
	form["summaryLength"] = "what_and_why"

	client.ActingAs(&user).PutJSON("/settings", form).AssertInvalid("aiMax", "summaryLanguage", "summaryLength")
}

func TestANewEmailCountsOnceItsLinkIsOpened(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User, func(u *models.User) { u.Email = "old@example.com" })
	reader := client.ActingAs(&user)

	reader.Post("/settings/email", url.Values{"email": {"new@example.com"}, "current_password": {"wrong"}}).
		AssertInvalid("current_password")
	reader.Post("/settings/email", url.Values{"email": {"New@Example.com"}, "current_password": {"password"}}).
		AssertRedirect("/settings")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email": "old@example.com", "pending_email": "new@example.com"})

	sent := emails.Queued[accounts.EmailChangeLink]()
	if len(sent) != 1 || sent[0].Queue != accounts.MailQueue {
		t.Fatalf("queued %d links, want one on the mail queue", len(sent))
	}
	link, _ := url.Parse(sent[0].Mailable.URL)

	// Until then the old address stays and nothing is locked.
	user, _ = model.Find[models.User](client.Context(), user.ID)
	client.ActingAs(&user).Get("/stream").AssertOK()
	client.ActingAs(&user).Get("/settings").AssertProp("pendingEmail", "new@example.com")

	// The link works on any device; signed out, it leads to signing in.
	client.Get(link.RequestURI()).AssertRedirect("/login")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email": "new@example.com", "pending_email": nil})
	user, _ = model.Find[models.User](client.Context(), user.ID)
	client.ActingAs(&user).Get(link.RequestURI()).AssertRedirect("/settings").
		AssertFlash("toast", "This link is no longer valid. Ask for a new one in Settings.")
}

func TestAnEmailChangeToATakenAddressGivesNothingAway(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(u *models.User) { u.Email = "taken@example.com" })
	user := client.Create(factories.User)

	client.ActingAs(&user).Post("/settings/email", url.Values{"email": {"taken@example.com"}, "current_password": {"password"}}).
		AssertRedirect("/settings").AssertFlash("toast", "We've sent a link to taken@example.com. Your current address stays until you open it.")

	if sent := emails.Queued[accounts.EmailChangeLink](); len(sent) != 0 {
		t.Errorf("queued %d links to a taken address", len(sent))
	}
	if notes := emails.Queued[accounts.AddressInUse](); len(notes) != 1 {
		t.Errorf("queued %d notes to the owner, want one", len(notes))
	}
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email": user.Email})
}

func TestAMistypedAddressCanBeCorrectedBeforeVerifying(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User.State(factories.Unverified), func(u *models.User) { u.Email = "typo@exampel.com" })
	reader := client.ActingAs(&user)

	reader.Get("/stream").AssertRedirect("/email/verify")
	reader.Get("/settings").AssertOK().AssertInertia("Settings/Show")
	reader.Post("/settings/email", url.Values{"email": {"right@example.com"}, "current_password": {"password"}}).
		AssertRedirect("/settings")

	link, _ := url.Parse(emails.Queued[accounts.EmailChangeLink]()[0].Mailable.URL)
	client.Get(link.RequestURI())
	user, _ = model.Find[models.User](client.Context(), user.ID)
	if user.Email != "right@example.com" || !user.HasVerifiedEmail() {
		t.Errorf("email %q verified %v, want the corrected address verified", user.Email, user.HasVerifiedEmail())
	}
}

func TestAccountsWithoutAPasswordSignInAgainToChangeTheirEmail(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "secret"}))
	emails := mailtest.New(client)
	github := social.GitHub
	user := client.Create(factories.User, func(u *models.User) {
		u.Password, u.Provider, u.ProviderID = nil, &github, new("gh-1")
	})
	reader := client.ActingAs(&user)

	reader.Get("/settings").AssertProp("emailCheck.password", false).AssertProp("emailCheck.confirmed", false)
	reader.Post("/settings/email", url.Values{"email": {"new@example.com"}}).AssertInvalid("email")

	reader.Get("/settings/email/confirmation").AssertRedirectContains("https://github.com/login/oauth/authorize")
	other := reader.FakeSocial(social.GitHub, &social.Profile{ID: "gh-2", Email: "x@example.com", EmailVerified: true})
	other.Get("/auth/github/callback").AssertRedirect("/settings")
	reader.Get("/settings").AssertProp("emailCheck.confirmed", false)

	reader.Get("/settings/email/confirmation")
	same := reader.FakeSocial(social.GitHub, &social.Profile{ID: "gh-1", Email: user.Email, EmailVerified: true})
	same.Get("/auth/github/callback").AssertRedirect("/settings")
	reader.Get("/settings").AssertProp("emailCheck.confirmed", true)
	reader.Post("/settings/email", url.Values{"email": {"new@example.com"}}).AssertRedirect("/settings")
	if sent := emails.Queued[accounts.EmailChangeLink](); len(sent) != 1 {
		t.Errorf("queued %d links, want one", len(sent))
	}

	client.Travel(16 * time.Minute)
	reader.Post("/settings/email", url.Values{"email": {"newer@example.com"}}).AssertInvalid("email")
}

func TestComingSoonAreasAreCalm(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	for _, path := range []string{"/friends", "/stats", "/agent"} {
		client.ActingAs(&user).Get(path).AssertOK().AssertInertia("ComingSoon")
	}
}
