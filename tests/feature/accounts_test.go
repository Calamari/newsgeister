package feature_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/accounts"
	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

func signUp(handle, email string) url.Values {
	return url.Values{"handle": {handle}, "email": {email}, "password": {"correct horse battery"}, "terms": {"1"}}
}

func TestPeopleSignUpWithAHandleAndVerifyTheirEmail(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.Post("/register", signUp("Night_Owl", "Owl@Example.com")).AssertRedirect("/email/verify")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email": "owl@example.com", "email_verified_at": nil})
	client.Get("/email/verify").AssertOK().AssertInertia("Auth/VerifyEmail").AssertProp("email", "owl@example.com")

	sent := emails.Queued[accounts.VerificationEmail]()
	if len(sent) != 1 || sent[0].Queue != accounts.MailQueue {
		t.Fatalf("queued %d verification emails (%+v), want one on the mail queue", len(sent), sent)
	}

	// Opened signed out in the browser that signed up, the link verifies the
	// email and the sign-in page says so; signing in shows no second note.
	link, _ := url.Parse(sent[0].Mailable.URL)
	client.Get(link.RequestURI()).AssertRedirect("/login").
		AssertFlash("toast", "Your email is confirmed. You can now sign in with it.")
	client.AssertDatabaseMissing("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
	client.Get(link.RequestURI()).AssertRedirect("/login").
		AssertFlash("toast", "Your email is confirmed. You can now sign in with it.")
	client.Post("/login", url.Values{"email": {"owl@example.com"}, "password": {"correct horse battery"}}).
		AssertRedirect("/stream").AssertFlashMissing("toast")
	client.Get("/stream").AssertOK().AssertInertia("Stream/Index")
}

func TestTheLinkInAnotherBrowserAsksToSignInFirst(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.Post("/register", signUp("night_owl", "owl@example.com")).AssertRedirect("/email/verify")
	link, _ := url.Parse(emails.Queued[accounts.VerificationEmail]()[0].Mailable.URL)

	// Whoever opens the link elsewhere may not be who signed up: the email
	// is verified only once they sign in.
	other := client.NewBrowser()
	other.Get(link.RequestURI()).AssertRedirect("/login").AssertFlash("toast", "Sign in to confirm your email.")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
	other.Post("/login", url.Values{"email": {"owl@example.com"}, "password": {"correct horse battery"}}).
		AssertRedirect(link.RequestURI())
	other.Get(link.RequestURI()).AssertRedirect("/sources").
		AssertFlash("toast", "Your email is verified. Add a few sources to start your stream.")
	client.AssertDatabaseMissing("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
}

func TestALinkVerifiesOnlyItsOwnAccount(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.Post("/register", signUp("night_owl", "owl@example.com")).AssertRedirect("/email/verify")
	owl, _ := url.Parse(emails.Queued[accounts.VerificationEmail]()[0].Mailable.URL)
	other := client.NewBrowser()
	other.Post("/register", signUp("lark", "lark@example.com")).AssertRedirect("/email/verify")

	// Lark's sign-up session doesn't open Night Owl's link.
	other.Get(owl.RequestURI()).AssertRedirect("/login")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email_verified_at": nil})

	// Nor does a link to an address the account no longer has.
	exec(t, client.Context(), `update users set email = 'owl2@example.com' where handle = 'night_owl'`)
	client.Get(owl.RequestURI()).AssertRedirect("/email/verify").
		AssertFlash("toast", "That link has expired or is not valid. Ask for a new one below.")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
}

func TestTheLinkOfAnAccountBeingDeletedVerifiesNothing(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.Post("/register", signUp("night_owl", "owl@example.com")).AssertRedirect("/email/verify")
	link, _ := url.Parse(emails.Queued[accounts.VerificationEmail]()[0].Mailable.URL)
	exec(t, client.Context(), `update users set deletion_requested_at = now() where handle = 'night_owl'`)

	client.Get(link.RequestURI()).AssertRedirect("/email/verify").
		AssertFlash("toast", "That link has expired or is not valid. Ask for a new one below.")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
}

func TestASignUpWithATakenEmailVerifiesNothingSignedOut(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.Post("/register", signUp("night_owl", "owl@example.com")).AssertRedirect("/email/verify")
	link, _ := url.Parse(emails.Queued[accounts.VerificationEmail]()[0].Mailable.URL)

	// This session's sign-up created nothing, so it proves nothing.
	other := client.NewBrowser()
	other.Post("/register", signUp("owl_again", "owl@example.com")).AssertRedirect("/email/verify")
	other.Get(link.RequestURI()).AssertRedirect("/login").AssertFlash("toast", "Sign in to confirm your email.")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
}

func TestABrokenVerificationLinkVerifiesNothing(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)

	client.Post("/register", signUp("night_owl", "owl@example.com")).AssertRedirect("/email/verify")
	link, _ := url.Parse(emails.Queued[accounts.VerificationEmail]()[0].Mailable.URL)
	query := link.Query()
	query.Set("signature", strings.Repeat("0", len(query.Get("signature"))))
	link.RawQuery = query.Encode()

	client.Get(link.RequestURI()).AssertRedirect("/email/verify").
		AssertFlash("toast", "That link has expired or is not valid. Ask for a new one below.")
	client.AssertDatabaseHas("users", db.Values{"handle": "night_owl", "email_verified_at": nil})
}

func TestSigningUpWithATakenEmailGivesNothingAway(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Create(factories.User, func(u *models.User) { u.Email = "kim@example.com" })

	taken := client.Post("/register", signUp("kim_again", "Kim@Example.com"))
	taken.AssertRedirect("/email/verify")
	client.Get("/email/verify").AssertOK().AssertInertia("Auth/VerifyEmail").AssertProp("email", "kim@example.com")
	client.Post("/email/verification-notification", nil).AssertFlash("toast", "We've sent you a new link.")

	client.AssertDatabaseCount("users", 1)
	client.AssertDatabaseMissing("users", db.Values{"handle": "kim_again"})
	if sent := emails.Queued[accounts.VerificationEmail](); len(sent) != 0 {
		t.Errorf("queued %d verification emails for a taken address", len(sent))
	}
	notes := emails.Queued[accounts.AddressInUse]()
	if len(notes) != 1 || notes[0].Queue != accounts.MailQueue {
		t.Fatalf("queued %d notes to the owner, want one on the mail queue", len(notes))
	}

	// A second try within the hour doesn't mail the owner again.
	client.Post("/register", signUp("kim_third", "kim@example.com")).AssertRedirect("/email/verify")
	if notes := emails.Queued[accounts.AddressInUse](); len(notes) != 1 {
		t.Errorf("queued %d notes, want still one", len(notes))
	}
}

func TestTheSharedUserNeverCarriesTheEmail(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/friends").AssertOK().AssertInertiaMatches(func(props *webtest.JSON) {
		props.Scope("auth.user", func(u *webtest.JSON) {
			u.Equals("handle", user.Handle).Equals("isAdmin", false).Equals("id", user.ID).Equals("paid", false).Equals("canUpgrade", true)
		}).Etc()
	})
}

func TestHandlesFollowTheRules(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(u *models.User) { u.Handle = "taken_one" })

	cases := map[string]string{
		"ab":                    "3 to 30",
		"has space":             "letters, digits",
		"dash-ed":               "letters, digits",
		"admin":                 "reserved",
		"support_team":          "reserved",
		"Taken_One":             "taken",
		strings.Repeat("a", 31): "3 to 30",
	}
	for handle, message := range cases {
		client.GetJSON("/handles/"+url.PathEscape(handle)).AssertOK().
			AssertJSONPath("available", false).
			AssertJSONPathWhere("message", func(got string) bool { return strings.Contains(got, message) })
	}

	client.GetJSON("/handles/fresh_reader").AssertOK().AssertJSONPath("available", true)
	client.Post("/register", signUp("admin", "new@example.com")).AssertInvalid("handle")
	client.Post("/register", signUp("TAKEN_ONE", "new@example.com")).AssertInvalid("handle")
	client.AssertDatabaseCount("users", 1)
}

func TestARenamedHandleStaysReservedForNinetyDays(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) { u.Handle = "old_name" })
	settings := map[string]any{
		"handle": "new_name", "email": user.Email, "factsMin": 30, "hypeMax": 70, "aiMax": 85,
		"showWhyEverywhere": true, "summaryLanguage": "en", "summaryLength": "what",
	}

	client.ActingAs(&user).PutJSON("/settings", settings).AssertRedirect("/settings")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "handle": "new_name"})

	client.GetJSON("/handles/old_name").AssertJSONPath("available", false)
	client.Post("/register", signUp("old_name", "someone@example.com")).AssertInvalid("handle")

	client.Travel(91 * 24 * time.Hour)
	client.GetJSON("/handles/old_name").AssertJSONPath("available", true)
}

func TestTheOwnerMayTakeTheirOldHandleBack(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) { u.Handle = "first_name" })
	settings := map[string]any{
		"handle": "second_name", "factsMin": 30, "hypeMax": 70, "aiMax": 85,
		"summaryLanguage": "en", "summaryLength": "what",
	}

	client.ActingAs(&user).PutJSON("/settings", settings).AssertRedirect("/settings")
	settings["handle"] = "first_name"
	user, _ = model.Find[models.User](client.Context(), user.ID)
	client.ActingAs(&user).PutJSON("/settings", settings).AssertInvalidMessage("handle", "You can change your handle once a day.")

	client.Travel(25 * time.Hour)
	client.ActingAs(&user).PutJSON("/settings", settings).AssertRedirect("/settings")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "handle": "first_name"})
	client.AssertDatabaseHas("handle_reservations", db.Values{"handle": "second_name", "user_id": user.ID})
	client.AssertDatabaseMissing("handle_reservations", db.Values{"handle": "first_name"})
}

func TestPeopleSignInAndOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.Post("/login", url.Values{"email": {user.Email}, "password": {"wrong"}}).AssertInvalid("email")
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).AssertRedirect("/stream")
	client.Get("/").AssertRedirect("/stream")
	client.Get("/login").AssertRedirect("/stream")

	client.Post("/logout", nil).AssertRedirect("/")
	client.Get("/stream").AssertRedirect("/login")
}

func TestWrongPasswordsAreRateLimited(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	for range 5 {
		client.Post("/login", url.Values{"email": {user.Email}, "password": {"guess"}}).AssertInvalid("email")
	}
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"password"}}).
		AssertInvalid("email")
	client.Get("/stream").AssertRedirect("/login")
}

func TestPeopleResetTheirPassword(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	user := client.Create(factories.User)

	client.Post("/forgot-password", url.Values{"email": {user.Email}}).AssertRedirect("/")
	client.Post("/forgot-password", url.Values{"email": {"nobody@example.com"}}).AssertRedirect("/")

	sent := emails.Queued[accounts.ResetPasswordEmail]()
	if len(sent) != 1 || sent[0].Queue != accounts.MailQueue {
		t.Fatalf("queued %d reset emails (%+v), want one on the mail queue", len(sent), sent)
	}
	link, _ := url.Parse(sent[0].Mailable.URL)
	client.Get(link.RequestURI()).AssertOK().AssertInertia("Auth/ResetPassword").AssertProp("email", user.Email)
	token := strings.TrimPrefix(link.Path, "/reset-password/")

	client.Post("/reset-password", url.Values{"token": {token}, "email": {user.Email}, "password": {"sturdy lantern pickle"}}).
		AssertRedirect("/login")
	client.Post("/login", url.Values{"email": {user.Email}, "password": {"sturdy lantern pickle"}}).AssertRedirect("/stream")
}

func TestSocialLoginIsHiddenWithoutKeys(t *testing.T) {
	client := tests.New(t)

	client.Get("/login").AssertOK().AssertInertia("Auth/Login").AssertInertiaMatches(func(props *webtest.JSON) {
		props.Count("socialProviders", 0).Etc()
	})
	client.Get("/auth/google/redirect").AssertNotFound()
}

func TestSocialLoginIsOfferedWithKeys(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "secret",
	}))

	client.Get("/register").AssertOK().AssertProp("socialProviders", []string{"github"})
}

func TestNewSocialAccountsChooseAHandle(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "secret",
	}))
	google := client.FakeSocial(social.Google, &social.Profile{ID: "g-1", Email: "Kim@example.com", EmailVerified: true})

	google.Get("/auth/google/callback").AssertRedirect("/signup/handle")
	client.Get("/signup/handle").AssertOK().AssertInertia("Auth/ChooseHandle").AssertProp("provider", "Google")
	client.Post("/signup/handle", url.Values{"handle": {"admin"}}).AssertInvalid("handle")
	client.Post("/signup/handle", url.Values{"handle": {"kim_reads"}, "terms": {"1"}}).AssertRedirect("/sources")

	client.AssertDatabaseHas("users", db.Values{"handle": "kim_reads", "email": "kim@example.com", "provider_id": "g-1", "password": nil})
	client.Get("/stream").AssertOK()

	client.Post("/logout", nil)
	google.Get("/auth/google/callback").AssertRedirect("/stream")
}

func TestSocialLoginRefusesAnUnverifiedEmail(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"MICROSOFT_CLIENT_ID": "id", "MICROSOFT_CLIENT_SECRET": "secret",
	}))
	ms := client.FakeSocial(social.Microsoft, &social.Profile{ID: "m-1", Email: "someone@example.com"})

	ms.Get("/auth/microsoft/callback").AssertRedirect("/login")
	client.FakeSocialDenied(social.Microsoft).Get("/auth/microsoft/callback").AssertRedirect("/login")
	client.AssertDatabaseCount("users", 0)
}

func TestClosedRegistrationTurnsNewPeopleAway(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"REGISTRATION_OPEN": "false"}))

	client.Get("/register").AssertOK().AssertProp("open", false)
	client.Post("/register", signUp("late_reader", "late@example.com")).AssertRedirect("/register")
	client.AssertDatabaseCount("users", 0)
}

func TestSocialLoginLinksAnExistingAccountByEmail(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "secret",
	}))
	user := client.Create(factories.User, func(u *models.User) { u.Email = "kim@example.com" })
	github := client.FakeSocial(social.GitHub, &social.Profile{ID: "gh-1", Email: "Kim@Example.com", EmailVerified: true})

	github.Get("/auth/github/callback").AssertRedirect("/stream")
	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "provider": "github", "provider_id": "gh-1"})
	client.AssertDatabaseCount("users", 1)
}

func TestClosingSignUpStopsAHalfFinishedSocialSignUp(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "secret",
	}))
	google := client.FakeSocial(social.Google, &social.Profile{ID: "g-1", Email: "kim@example.com", EmailVerified: true})
	google.Get("/auth/google/callback").AssertRedirect("/signup/handle")

	// Sign-up closes while they choose a handle.
	services.From(client.Context()).Accounts.RegistrationOpen = false
	client.Post("/signup/handle", url.Values{"handle": {"kim_reads"}, "terms": {"1"}}).AssertRedirect("/login")
	client.AssertDatabaseCount("users", 0)
}

func TestSignUpRefusesPasswordsThatAreEasyToGuess(t *testing.T) {
	client := tests.New(t)

	for _, password := range []string{"password", "12345678", "sommer2024"} {
		form := signUp("night_owl", "owl@example.com")
		form.Set("password", password)
		client.Post("/register", form).AssertInvalidMessage("password", accounts.PasswordMessage)
	}

	form := signUp("night_owl", "owl@example.com")
	form.Set("password", "short")
	client.Post("/register", form).AssertInvalidMessage("password", "The password field must be at least 8 characters.")
}
