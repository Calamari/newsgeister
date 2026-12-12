package feature_test

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/internal/domain"
	"app/internal/legal"
	applegal "app/legal"
	"app/resources"
	"app/tests"
)

// legalEnv is the operator's data, and lets production start while the
// legal pages are stubs (TestProductionRefusesStubLegalPages).
var legalEnv = map[string]string{
	"LEGAL_NAME": "Erika Mustermann", "LEGAL_ADDRESS": `Musterstraße 1\n12345 Berlin`, "LEGAL_EMAIL": "hallo@example.org",
	"LEGAL_ALLOW_STUBS": "true",
}

func TestProductionRefusesToStartWithoutTheOperatorsData(t *testing.T) {
	for _, missing := range []string{"LEGAL_NAME", "LEGAL_ADDRESS", "LEGAL_EMAIL"} {
		t.Run(missing, func(t *testing.T) {
			env := productionEnv(nil)
			delete(env, missing)
			options := bootstrap.Options()
			options.Env = config.NewEnv(env)
			app, err := laravel.New(options)
			if err == nil {
				_ = app.Close()
				t.Fatalf("production started without %s", missing)
			}
			if !strings.Contains(err.Error(), missing) {
				t.Errorf("error = %v, want it to name %s", err, missing)
			}
		})
	}

	options := bootstrap.Options()
	options.Env = config.NewEnv(productionEnv(nil))
	app, err := laravel.New(options)
	if err != nil {
		t.Fatalf("production with the LEGAL_* values: %v", err)
	}
	_ = app.Close()
}

func TestEveryLegalPageRendersInBothLanguages(t *testing.T) {
	client := tests.New(t)
	titles := map[string][2]string{
		"impressum": {"Legal notice (Impressum)", "Impressum"},
		"privacy":   {"Privacy policy", "Datenschutzerklärung"},
		"terms":     {"Terms of service", "Nutzungsbedingungen"},
	}
	for _, page := range legal.Pages {
		for i, lang := range []string{"en", "de"} {
			res := client.WithHeader("Accept-Language", lang+";q=0.9").Get("/"+page).AssertOK().
				AssertInertia("Legal/Show").AssertProp("title", titles[page][i]).AssertProp("locale", lang)
			html := res.Prop[string]("html")
			// Locally, what config doesn't set shows as a placeholder.
			if !strings.Contains(html, legal.Placeholder("LEGAL_EMAIL")) {
				t.Errorf("%s (%s) shows no placeholder for LEGAL_EMAIL locally", page, lang)
			}
			if strings.Contains(html, "{{") || strings.Contains(html, "raw HTML omitted") {
				t.Errorf("%s (%s) has template or HTML left in it", page, lang)
			}
		}
	}
}

func TestTheLanguageSwitchWinsOverTheBrowser(t *testing.T) {
	client := tests.New(t)
	res := client.WithHeader("Accept-Language", "de-DE,de;q=0.9").From("/privacy").
		Post("/locale", url.Values{"locale": {"en"}}).AssertRedirect("/privacy")
	if c := res.Cookie("locale"); c == nil || !c.HttpOnly {
		t.Fatalf("locale cookie = %+v, want an HttpOnly cookie", c)
	}
	client.WithHeader("Accept-Language", "de").Get("/privacy").AssertProp("locale", "en")
	client.Post("/locale", url.Values{"locale": {"fr"}}).AssertInvalid("locale")
	tests.New(t).WithHeader("Accept-Language", "fr-FR, de;q=0.5").Get("/").AssertProp("locale", "de")
	tests.New(t).WithHeader("Accept-Language", "fr-FR").Get("/").AssertProp("locale", "en")
}

func TestLegalPagesShowNoPlaceholderWithProductionConfig(t *testing.T) {
	env := map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com", "QUEUE_CONNECTION": "database",
		"EMAIL_HMAC_KEY": "base64:b3duLWtleS1mb3ItZW1haWwtaG1hY3MuLi4uLi4uLi4uLi4="}
	maps.Copy(env, legalEnv)
	client := tests.New(t, laraveltest.Env(env))
	for _, page := range legal.Pages {
		for _, lang := range legal.Languages {
			html := client.WithHeader("Accept-Language", lang).Get("/" + page).AssertOK().Prop[string]("html")
			if strings.Contains(html, "is not set]") {
				t.Errorf("%s (%s) shows a placeholder in production: %s", page, lang, html)
			}
			if page == "impressum" && (!strings.Contains(html, "Erika Mustermann") || !strings.Contains(html, "12345 Berlin")) {
				t.Errorf("the %s Impressum doesn't name the operator: %s", lang, html)
			}
		}
	}
}

// The privacy policy quotes each retention period from internal/domain,
// so the page and the jobs that delete the data can't disagree.
//
// The served privacy policy is a stub until the product owner writes it,
// so this renders the draft in docs/legal/drafts; the periods themselves
// are listed in docs/how-to/legal.md (TestTheRetentionTableMatchesTheCode).
func TestThePrivacyPolicyQuotesTheRetentionPeriods(t *testing.T) {
	client := tests.New(t)
	html, err := legal.Render(os.DirFS("../../docs/legal/drafts"), "en", "privacy", applegal.PageFor(client.Context(), "en"))
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]time.Duration{
		"agent conversations": domain.RetainAgentConversations, "invites": domain.RetainInvites,
		"exports": domain.RetainExports, "digest sends": domain.RetainDigestSends, "reports": domain.RetainReports,
		"deleted handles": domain.RetainDeletedHandles, "failed jobs": domain.RetainFailedJobs,
		"backups": domain.RetainBackups, "logs": domain.RetainLogs, "password resets": domain.RetainPasswordResets,
	} {
		if !strings.Contains(html, legal.Period("en", d)) {
			t.Errorf("the privacy policy doesn't quote %s (%s)", name, legal.Period("en", d))
		}
	}
	if !strings.Contains(html, "8 years from the end of the year") {
		t.Error("the privacy policy doesn't quote the receipts' period")
	}
}

// docs/how-to/legal.md is the one list of retention periods; it must
// match internal/domain/retention.go.
func TestTheRetentionTableMatchesTheCode(t *testing.T) {
	doc, err := os.ReadFile("../../docs/how-to/legal.md")
	if err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]time.Duration{
		"RetainAgentConversations": domain.RetainAgentConversations, "RetainInvites": domain.RetainInvites,
		"RetainLimitUses": domain.RetainLimitUses, "RetainExports": domain.RetainExports,
		"RetainPasswordResets": domain.RetainPasswordResets, "RetainDigestSends": domain.RetainDigestSends,
		"RetainDigestLinkHits": domain.RetainDigestLinkHits, "RetainRawHTML": domain.RetainRawHTML,
		"RetainBillingEvents": domain.RetainBillingEvents, "RetainFailedJobs": domain.RetainFailedJobs,
		"RetainScheduleRuns": domain.RetainScheduleRuns, "RetainEvalFlagReaders": domain.RetainEvalFlagReaders,
		"RetainGoneAddresses": domain.RetainGoneAddresses, "RetainClosedBillingCustomers": domain.RetainClosedBillingCustomers,
		"RetainDeletedHandles": domain.RetainDeletedHandles, "RetainReports": domain.RetainReports,
		"RetainLogs": domain.RetainLogs, "RetainBackups": domain.RetainBackups,
		"RetainMailWebhooks": domain.RetainMailWebhooks, "RetainItemImages": domain.RetainItemImages,
	} {
		row := "| `" + name + "` | " + legal.Period("en", d) + " |"
		if !strings.Contains(string(doc), row) {
			t.Errorf("docs/how-to/legal.md has no row %q", row)
		}
	}
	if row := fmt.Sprintf("| `RetainReceiptYears` | %d years |", domain.RetainReceiptYears); !strings.Contains(string(doc), row) {
		t.Errorf("docs/how-to/legal.md has no row %q", row)
	}
}

// Production refuses to start while a legal page is a stub, unless
// LEGAL_ALLOW_STUBS is true (staging, deploy tests).
func TestProductionRefusesStubLegalPages(t *testing.T) {
	if len(legal.Stubs(resources.Legal)) == 0 {
		t.Skip("no legal page is a stub any more")
	}
	env := productionEnv(nil)
	delete(env, "LEGAL_ALLOW_STUBS")
	options := bootstrap.Options()
	options.Env = config.NewEnv(env)
	app, err := laravel.New(options)
	if err == nil {
		_ = app.Close()
		t.Fatal("production started with stub legal pages")
	}
	if !strings.Contains(err.Error(), "en/impressum") || !strings.Contains(err.Error(), "LEGAL_ALLOW_STUBS") {
		t.Errorf("error = %v, want it to name the stubs and LEGAL_ALLOW_STUBS", err)
	}

	env["LEGAL_ALLOW_STUBS"] = "true"
	options = bootstrap.Options()
	options.Env = config.NewEnv(env)
	if app, err = laravel.New(options); err != nil {
		t.Fatalf("production with LEGAL_ALLOW_STUBS=true: %v", err)
	}
	_ = app.Close()
}

// A stub shows its title, that the text is being written, and the
// operator's contact block; the Impressum links the contact form.
func TestTheStubPagesShowTheOperator(t *testing.T) {
	client := tests.New(t, laraveltest.Env(legalEnv))
	for _, page := range legal.Pages {
		for _, lang := range legal.Languages {
			html := client.WithHeader("Accept-Language", lang).Get("/" + page).AssertOK().Prop[string]("html")
			want := []string{"Erika Mustermann", "Musterstraße 1<br>\n12345 Berlin", "hallo@example.org",
				map[string]string{"en": "This text is still being written.", "de": "Dieser Text wird gerade geschrieben."}[lang]}
			if page == "impressum" {
				want = append(want, `href="/contact"`)
			}
			for _, w := range want {
				if !strings.Contains(html, w) {
					t.Errorf("%s (%s) doesn't have %q: %s", page, lang, w, html)
				}
			}
			if strings.Contains(html, "stub: true") {
				t.Errorf("%s (%s) shows its front matter", page, lang)
			}
		}
	}
}
