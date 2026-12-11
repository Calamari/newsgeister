package feature_test

import (
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"

	"app/bootstrap"
	"app/handlers/contacts"
	applegal "app/legal"
	"app/services"
	"app/tests"
)

// A LEGAL_* value is plain text: Markdown in it shows as typed, and an
// address keeps its lines. The optional company fields show when set.
func TestTheOperatorsDataIsPlainText(t *testing.T) {
	env := map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com", "QUEUE_CONNECTION": "database",
		"EMAIL_HMAC_KEY": "base64:b3duLWtleS1mb3ItZW1haWwtaG1hY3MuLi4uLi4uLi4uLi4="}
	maps.Copy(env, legalEnv)
	maps.Copy(env, map[string]string{
		"LEGAL_NAME":           "  *Erika* [Mustermann](http://evil.example)  ",
		"LEGAL_ADDRESS":        `Musterstraße 1\n\n  # 12345 Berlin  `,
		"LEGAL_FORM":           "UG (haftungsbeschränkt)",
		"LEGAL_REPRESENTATIVE": "Erika Mustermann",
		"LEGAL_REGISTER":       "Amtsgericht Berlin-Charlottenburg, HRB 12345",
	})
	client := tests.New(t, laraveltest.Env(env))
	for _, lang := range []string{"en", "de"} {
		html := client.WithHeader("Accept-Language", lang).Get("/impressum").AssertOK().Prop[string]("html")
		for _, want := range []string{
			"*Erika* [Mustermann](http://evil.example), UG (haftungsbeschränkt)",
			"Musterstraße 1<br>\n# 12345 Berlin",
			"Erika Mustermann", "HRB 12345", `href="/contact"`,
		} {
			if !strings.Contains(html, want) {
				t.Errorf("the %s Impressum doesn't have %q: %s", lang, want, html)
			}
		}
		for _, bad := range []string{"<em>", "evil.example\"", "<h1>12345", "<h1># 12345"} {
			if strings.Contains(html, bad) {
				t.Errorf("the %s Impressum renders an operator value as Markdown (%q): %s", lang, bad, html)
			}
		}
	}
}

// A value that is empty once trimmed (spaces, or a literal \n) is missing,
// and LEGAL_EMAIL must be an address.
func TestProductionRefusesBlankOrBrokenLegalValues(t *testing.T) {
	for name, change := range map[string]map[string]string{
		"LEGAL_NAME":    {"LEGAL_NAME": "   "},
		"LEGAL_ADDRESS": {"LEGAL_ADDRESS": `\n`},
		"LEGAL_EMAIL":   {"LEGAL_EMAIL": "Erika <hallo@example.org>"},
	} {
		t.Run(name, func(t *testing.T) {
			env := productionEnv(nil)
			maps.Copy(env, change)
			options := bootstrap.Options()
			options.Env = config.NewEnv(env)
			app, err := laravel.New(options)
			if err == nil {
				_ = app.Close()
				t.Fatalf("production started with %v", change)
			}
			if !strings.Contains(err.Error(), name) {
				t.Errorf("error = %v, want it to name %s", err, name)
			}
		})
	}
}

// Unset, APP_NAME is the app's own name, never the framework's.
func TestTheAppIsNeverCalledLaravel(t *testing.T) {
	env := config.NewEnv(map[string]string{})
	cfg := config.FromEnv(env)
	services.ConfigureApp(cfg, env)
	if cfg.App.Name != "NewsGeister" || cfg.Mail.FromName != "NewsGeister" || cfg.Session.Cookie != "newsgeister_session" ||
		strings.Contains(strings.ToLower(cfg.Cache.Prefix), "laravel") {
		t.Errorf("without APP_NAME: name %q, mail from %q, cookie %q, cache prefix %q",
			cfg.App.Name, cfg.Mail.FromName, cfg.Session.Cookie, cfg.Cache.Prefix)
	}

	env = config.NewEnv(map[string]string{"APP_NAME": "Morgenblatt"})
	cfg = config.FromEnv(env)
	services.ConfigureApp(cfg, env)
	if cfg.App.Name != "Morgenblatt" {
		t.Errorf("APP_NAME = %q, want the configured one", cfg.App.Name)
	}

	client := tests.New(t)
	for _, page := range []string{"impressum", "privacy", "terms"} {
		for _, lang := range []string{"en", "de"} {
			client.WithHeader("Accept-Language", lang).Get("/" + page).AssertOK().AssertDontSee("Laravel")
		}
	}
}

// <html lang> is the language the page is written in: signed-in pages are
// English, guest pages follow the request's language.
func TestTheHTMLLangIsThePagesLanguage(t *testing.T) {
	client := tests.New(t)
	client.WithHeader("Accept-Language", "de").Get("/login").AssertOK().AssertSee(`<html lang="de">`)
	client.WithHeader("Accept-Language", "de").Get("/impressum").AssertOK().AssertSee(`<html lang="de">`)

	mara := person(t, client, "mara")
	as := client.ActingAs(&mara).WithHeader("Accept-Language", "de")
	as.Get("/settings").AssertOK().AssertSee(`<html lang="en">`)
	as.Get("/privacy").AssertOK().AssertSee(`<html lang="de">`)
}

// The bilingual pages are listed twice, for the server and for the
// client's visits; both lists match, name real pages and include every
// guest page with texts in both languages.
func TestTheBilingualPagesAreListedOnce(t *testing.T) {
	source, err := os.ReadFile("../../resources/js/lib/i18n.ts")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)export const bilingualPages = \[(.*?)\];`).FindSubmatch(source)
	if block == nil {
		t.Fatal("no bilingualPages in i18n.ts")
	}
	var client []string
	for _, m := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(block[1], -1) {
		client = append(client, string(m[1]))
	}
	if !slices.Equal(client, applegal.Bilingual) {
		t.Errorf("bilingualPages = %v, legal.Bilingual = %v", client, applegal.Bilingual)
	}
	for _, page := range applegal.Bilingual {
		if _, err := os.Stat("../../resources/js/pages/" + page + ".tsx"); err != nil {
			t.Errorf("legal.Bilingual names %s, which isn't a page", page)
		}
	}
	for _, page := range []string{"Welcome", "Auth/Login", "Reports/New", "Reports/Objection", "Invites/Show", "Contact/Show"} {
		text, err := os.ReadFile("../../resources/js/pages/" + page + ".tsx")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), "useTexts(") && !slices.Contains(applegal.Bilingual, page) {
			t.Errorf("%s has texts in both languages but isn't in legal.Bilingual", page)
		}
	}
}

// The contact form mails LEGAL_EMAIL with the sender as Reply-To, sends
// the sender nothing and is linked from the Impressum.
func TestTheContactFormMailsTheOperator(t *testing.T) {
	client := tests.New(t, laraveltest.Env(legalEnv))
	emails := mailtest.New(client)

	for _, lang := range []string{"en", "de"} {
		html := client.WithHeader("Accept-Language", lang).Get("/impressum").Prop[string]("html")
		if !strings.Contains(html, `href="/contact"`) {
			t.Errorf("the %s Impressum doesn't link the contact form", lang)
		}
	}
	client.Get("/contact").AssertOK().AssertInertia("Contact/Show").AssertProp("available", true)

	client.From("/contact").Post("/contact", url.Values{"message": {"Hello there, a question."}}).AssertInvalid("email")
	client.From("/contact").Post("/contact", url.Values{"email": {"kim@example.org"}, "message": {"short"}}).AssertInvalid("message")
	client.From("/contact").Post("/contact", url.Values{
		"name": {"Kim"}, "email": {"Kim@Example.org"}, "message": {"Hello there, a question about my data."},
	}).AssertRedirect("/contact")

	queued := emails.Queued[contacts.Message]()
	if len(queued) != 1 {
		t.Fatalf("%d contact emails queued, want 1", len(queued))
	}
	m := queued[0]
	if !m.HasTo("hallo@example.org") || len(m.Email.To) != 1 || len(m.Email.CC)+len(m.Email.BCC) != 0 {
		t.Errorf("the message went to %v (cc %v, bcc %v), want only LEGAL_EMAIL", m.Email.To, m.Email.CC, m.Email.BCC)
	}
	if !slices.Equal(m.Email.ReplyTo, []mail.Address{mail.Addr("kim@example.org")}) {
		t.Errorf("Reply-To = %v, want the sender", m.Email.ReplyTo)
	}
	if !strings.Contains(m.Email.HTML, "Hello there, a question about my data.") || m.Queue != "mail" {
		t.Errorf("the email doesn't carry the message, or isn't on the mail queue (%q)", m.Queue)
	}
	for _, e := range emails.QueuedEmails() {
		if e.HasTo("kim@example.org") {
			t.Error("the sender got a copy")
		}
	}

	// Signed in, the answer goes to the account's address.
	mara := person(t, client, "mara")
	client.ActingAs(&mara).From("/contact").Post("/contact", url.Values{"message": {"A question about my account."}}).
		AssertRedirect("/contact")
	if q := emails.Queued[contacts.Message](); len(q) != 2 || !slices.Equal(q[1].Email.ReplyTo, []mail.Address{mail.Addr("mara@example.com")}) {
		t.Errorf("signed in, Reply-To = %v, want the account's address", q[len(q)-1].Email.ReplyTo)
	}
}

func TestTheContactFormIsLimited(t *testing.T) {
	client := tests.New(t, laraveltest.Env(legalEnv))
	emails := mailtest.New(client)
	form := url.Values{"email": {"kim@example.org"}, "message": {"Hello there, a question."}}
	for range 3 {
		client.From("/contact").Post("/contact", form).AssertRedirect("/contact")
	}
	client.From("/contact").Post("/contact", form).AssertInvalid("message")
	if n := len(emails.Queued[contacts.Message]()); n != 3 {
		t.Errorf("%d messages sent, want 3", n)
	}
}

// Locally, without LEGAL_EMAIL, the form says it isn't set up and sends
// nothing.
func TestTheContactFormNeedsLegalEmail(t *testing.T) {
	client := tests.New(t)
	emails := mailtest.New(client)
	client.Get("/contact").AssertOK().AssertProp("available", false)
	client.From("/contact").Post("/contact", url.Values{"email": {"kim@example.org"}, "message": {"Hello there, a question."}}).
		AssertInvalid("message")
	emails.AssertNothingSent()
}

// New terms apply only once accepted: neither time nor using the app
// changes the version a person accepted.
func TestSilenceNeverAcceptsNewTerms(t *testing.T) {
	client := tests.New(t)
	mara := person(t, client, "mara")
	exec(t, client.Context(), `update users set terms_version = '2000-01-01' where id = $1`, mara.ID)
	as := client.ActingAs(&mara)
	as.Get("/stream").AssertOK()
	client.Travel(60 * 24 * time.Hour)
	as.Get("/settings").AssertOK()
	client.AssertDatabaseHas("users", db.Values{"id": mara.ID, "terms_version": "2000-01-01"})
	as.From("/settings").Post("/terms/acceptance", nil).AssertRedirect("/settings")
	if version, _ := acceptedTerms(t, client, "mara"); version == "2000-01-01" {
		t.Error("Accept didn't record the current terms")
	}
}
