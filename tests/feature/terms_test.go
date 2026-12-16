package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/auth/social"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	internallegal "app/internal/legal"
	"app/models"
	"app/tests"
)

// acceptedTerms returns the version of the terms the person with handle
// accepted, and whether the time was stored with it.
func acceptedTerms(t *testing.T, client *laraveltest.Client, handle string) (string, bool) {
	t.Helper()
	ctx := client.Context()
	var version *string
	var at bool
	if err := db.From(ctx).QueryRowContext(ctx, `select terms_version, terms_accepted_at is not null from users where handle = $1`, handle).
		Scan(&version, &at); err != nil {
		t.Fatal(err)
	}
	if version == nil {
		return "", at
	}

	return *version, at
}

// §1: no account without "I accept the terms", by email or with a
// provider.
func TestSigningUpNeedsTheTermsCheckbox(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "secret"}))
	mailtest.New(client)

	form := signUp("no_terms", "no_terms@example.org")
	form.Del("terms")
	client.From("/register").Post("/register", form).AssertInvalid("terms")
	client.AssertDatabaseMissing("users", db.Values{"handle": "no_terms"})

	google := client.FakeSocial(social.Google, &social.Profile{ID: "g-terms", Email: "kim@example.com", EmailVerified: true})
	google.Get("/auth/google/callback").AssertRedirect("/signup/handle")
	client.From("/signup/handle").Post("/signup/handle", url.Values{"handle": {"kim_terms"}}).AssertInvalid("terms")
	client.AssertDatabaseMissing("users", db.Values{"handle": "kim_terms"})
}

// §1: sign-up by email, with a provider and through an invite link each
// store the version of the terms and when it was accepted.
func TestEverySignUpPathStoresTheTermsVersion(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "secret", "REGISTRATION_OPEN": "false",
	}))
	mailtest.New(client)
	want := internallegal.CurrentTerms.Version

	// Through an invite link (sign-up is closed without one).
	mara := person(t, client, "mara")
	link := client.ActingAs(&mara).From("/friends").Post("/invite-links", nil).Flash[string]("inviteLink")
	u, err := url.Parse(link)
	if err != nil || link == "" {
		t.Fatalf("no invite link: %q", link)
	}
	invited := client.NewBrowser()
	invited.Get(u.Path).AssertOK()
	invited.Post("/register", signUp("invited_one", "invited@example.org")).AssertRedirect("/email/verify")

	// With a provider (open with an invite only, so open sign-up for it).
	open := tests.New(t, laraveltest.Env(map[string]string{"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "secret"}))
	mailtest.New(open)
	google := open.FakeSocial(social.Google, &social.Profile{ID: "g-terms-2", Email: "lu@example.com", EmailVerified: true})
	google.Get("/auth/google/callback").AssertRedirect("/signup/handle")
	open.Post("/signup/handle", url.Values{"handle": {"lu_social"}, "terms": {"1"}}).AssertRedirect("/sources")

	// By email.
	open.NewBrowser().Post("/register", signUp("by_email", "by_email@example.org")).AssertRedirect("/email/verify")

	for _, c := range []struct {
		client *laraveltest.Client
		handle string
	}{{client, "invited_one"}, {open, "lu_social"}, {open, "by_email"}} {
		version, at := acceptedTerms(t, c.client, c.handle)
		if version != want || !at {
			t.Errorf("@%s accepted %q (time stored: %v), want %q", c.handle, version, at, want)
		}
	}
}

// §1: someone who accepted an older version sees a banner with the change
// until they accept the new one; it doesn't stop them.
func TestNewTermsShowABannerUntilAccepted(t *testing.T) {
	client := tests.New(t)
	old := "2000-01-01"
	ana := person(t, client, "ana_terms", func(u *models.User) { u.TermsVersion = &old })
	as := client.ActingAs(&ana)

	as.Get("/stream").AssertOK().
		AssertProp("termsUpdate.version", internallegal.CurrentTerms.Version).
		AssertProp("termsUpdate.blocking", false).
		AssertProp("termsUpdate.changes", internallegal.CurrentTerms.Changes["en"])
	as.From("/stream").Post("/terms/acceptance", nil).AssertRedirect("/stream")
	if version, at := acceptedTerms(t, client, "ana_terms"); version != internallegal.CurrentTerms.Version || !at {
		t.Fatalf("accepted %q (time stored: %v)", version, at)
	}
	// ActingAs keeps the model it was given; a session loads it afresh.
	again := reloadUser(t, client, ana.ID)
	client.ActingAs(&again).Get("/stream").AssertOK().AssertProp("termsUpdate", nil)
}

func reloadUser(t *testing.T, client *laraveltest.Client, id int64) models.User {
	t.Helper()
	u, err := model.Find[models.User](client.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

// §1: the blocking mechanism (for a change to the paid terms) is built but
// off. Switched on, it sends people to the terms until they accept, and
// leaves the legal pages, Settings and signing out reachable.
func TestBlockingTermsSendPeopleToTheTermsFirst(t *testing.T) {
	if internallegal.CurrentTerms.Blocking {
		t.Fatal("the current terms block: phase 8a launches with a banner only")
	}
	client := tests.New(t)
	old := "2000-01-01"
	ana := person(t, client, "ana_block", func(u *models.User) { u.TermsVersion = &old })
	as := client.ActingAs(&ana).WithoutRedirects()
	as.Get("/stream").AssertOK()

	saved := internallegal.CurrentTerms
	internallegal.CurrentTerms.Blocking = true
	internallegal.CurrentTerms.Version = "2099-01-01"
	t.Cleanup(func() { internallegal.CurrentTerms = saved })

	as.Get("/stream").AssertRedirect("/terms")
	as.Get("/friends").AssertRedirect("/terms")
	// And the installed app's files: a browser refuses a redirected service worker.
	for _, open := range []string{"/terms", "/privacy", "/impressum", "/settings", "/offline", "/sw.js", "/manifest.webmanifest"} {
		as.Get(open).AssertOK()
	}
	as.From("/terms").Post("/terms/acceptance", nil).AssertRedirect("/terms")
	again := reloadUser(t, client, ana.ID)
	client.ActingAs(&again).WithoutRedirects().Get("/stream").AssertOK()

	// Nobody signed out is stopped.
	client.NewBrowser().WithoutRedirects().Get("/login").AssertOK()
}
