// Package legal adapts internal/legal to the app: the language of the
// screens (Locale), the data the legal pages are rendered with (Page), and
// the terms a signed-in person has accepted.
package legal

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/cookie"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/legal"
	"app/resources"
	"app/services"
)

// Cookie is the name of the cookie the language switch sets. It holds
// "en" or "de" and is set only when the person uses the switch.
const Cookie = "locale"

type localeKey struct{}

// Locale picks the language of the screens: the switch's cookie, else the
// browser's Accept-Language.
type Locale struct{}

func (Locale) Handle(r *web.Request, next web.Next) *web.Response {
	lang := ""
	if c, err := r.Cookie(Cookie); err == nil && legal.Supported(c.Value) {
		lang = c.Value
	}
	if lang == "" {
		lang = legal.Match(r.Header.Get("Accept-Language"))
	}
	res := next(r.WithContext(context.WithValue(r.Context(), localeKey{}, lang)))

	return res.WithHeader("Vary", "Accept-Language, Cookie").WithHeader("Content-Language", lang)
}

// WithLang is ctx in the language lang, for work outside a request such as
// a queued job; an unsupported lang leaves ctx as it is.
func WithLang(ctx context.Context, lang string) context.Context {
	if !legal.Supported(lang) {
		return ctx
	}

	return context.WithValue(ctx, localeKey{}, lang)
}

// Lang is the request's language: "en" or "de".
func Lang(ctx context.Context) string {
	if lang, ok := ctx.Value(localeKey{}).(string); ok {
		return lang
	}

	return legal.Languages[0]
}

// EnglishOnly are the page prefixes that are written in English only: the
// local dev pages. Every other page is in the request's language, English
// or German. englishOnly in resources/js/lib/i18n.ts is the same list, for
// the client's navigation; tests/feature/legal_review_test.go keeps both in
// step.
var EnglishOnly = []string{"Dev/"}

// PageLang is the language page component is shown in, for <html lang>:
// locale (the request's language), or English on an English-only page.
func PageLang(component string, locale any) string {
	l, ok := locale.(string)
	if !ok || !legal.Supported(l) {
		return legal.Languages[0]
	}
	for _, prefix := range EnglishOnly {
		if strings.HasPrefix(component, prefix) {
			return legal.Languages[0]
		}
	}

	return l
}

// Pick returns the text for the request's language.
func Pick(ctx context.Context, en, de string) string {
	if Lang(ctx) == "de" {
		return de
	}

	return en
}

// Page is what a legal page's Markdown is rendered with.
type Page struct {
	Lang     string
	AppName  string
	AppURL   string
	Operator Operator
	// BillingOn shows the paid plan and Mollie; AIOn shows Anthropic.
	BillingOn    bool
	AIOn         bool
	PriceMonthly string
	PriceYearly  string
	Terms        legal.Terms
	Retain       Retention
	// ExcerptLength is domain.ExcerptLength.
	ExcerptLength int
	// SessionCookie is the session cookie's name.
	SessionCookie string
}

// Operator is services.Legal as the pages show it: in production a value
// config doesn't set is empty (the page leaves it out); elsewhere it is a
// visible placeholder. Every value is plain text: it is escaped for the
// Markdown the pages are written in (Plain), and the lines of an address
// are kept as line breaks.
type Operator struct {
	Name, Address, Email, Phone, VATID, EditorialResponsible string
	SupervisoryAuthority, HostingProvider, MailProvider      string
	Form, Representative, Register, EditorialAddress         string
}

// Retention are the periods of internal/domain the privacy policy quotes.
type Retention struct {
	AgentConversations, Invites, LimitUses, Exports, PasswordResets time.Duration
	DigestSends, DigestLinkHits, RawHTML, BillingEvents, FailedJobs time.Duration
	EvalFlagReaders, DeletedHandles, Reports, Logs, Backups         time.Duration
	Session, GoneAddresses, ClosedBillingCustomers                  time.Duration
	ReceiptYears                                                    int
}

// PageFor builds the data of the legal pages in lang.
func PageFor(ctx context.Context, lang string) Page {
	cfg := config.From(ctx)
	svc := services.From(ctx)
	production := cfg.App.Env == config.Production
	value := func(v, name string, required bool) string {
		if v != "" || (production && !required) {
			return legal.Plain(v)
		}
		return legal.Plain(legal.Placeholder(name))
	}
	l := svc.Legal
	op := Operator{
		Name:                 value(l.Name, "LEGAL_NAME", true),
		Address:              value(l.Address, "LEGAL_ADDRESS", true),
		Email:                value(l.Email, "LEGAL_EMAIL", true),
		Phone:                value(l.Phone, "LEGAL_PHONE", false),
		VATID:                value(l.VATID, "LEGAL_VAT_ID", false),
		EditorialResponsible: legal.Plain(l.EditorialResponsible),
		SupervisoryAuthority: value(l.SupervisoryAuthority, "LEGAL_SUPERVISORY_AUTHORITY", false),
		HostingProvider:      value(l.HostingProvider, "LEGAL_HOSTING_PROVIDER", false),
		MailProvider:         value(l.MailProvider, "LEGAL_MAIL_PROVIDER", false),
		// Optional and only for a company: left out when unset, also
		// locally.
		Form:             legal.Plain(l.Form),
		Representative:   legal.Plain(l.Representative),
		Register:         legal.Plain(l.Register),
		EditorialAddress: legal.Plain(l.EditorialAddress),
	}
	if op.EditorialResponsible == "" {
		op.EditorialResponsible = op.Name
	}
	if op.EditorialAddress == "" {
		op.EditorialAddress = op.Address
	}
	session := cfg.Session.Lifetime

	return Page{
		Lang:         lang,
		AppName:      cfg.App.Name,
		AppURL:       cfg.App.URL,
		Operator:     op,
		BillingOn:    svc.Billing.Enabled,
		AIOn:         svc.AI.Anthropic != nil,
		PriceMonthly: svc.Billing.PriceMonthly.String(),
		PriceYearly:  svc.Billing.PriceYearly.String(),
		Terms:        legal.CurrentTerms,
		Retain: Retention{
			AgentConversations:     domain.RetainAgentConversations,
			Invites:                svc.Social.InviteLifetime,
			LimitUses:              domain.RetainLimitUses,
			Exports:                domain.RetainExports,
			PasswordResets:         domain.RetainPasswordResets,
			DigestSends:            domain.RetainDigestSends,
			DigestLinkHits:         domain.RetainDigestLinkHits,
			RawHTML:                svc.RawHTML.Retention,
			BillingEvents:          domain.RetainBillingEvents,
			FailedJobs:             domain.RetainFailedJobs,
			EvalFlagReaders:        domain.RetainEvalFlagReaders,
			DeletedHandles:         domain.RetainDeletedHandles,
			Reports:                domain.RetainReports,
			Logs:                   domain.RetainLogs,
			Backups:                domain.RetainBackups,
			Session:                session,
			GoneAddresses:          domain.RetainGoneAddresses,
			ClosedBillingCustomers: domain.RetainClosedBillingCustomers,
			ReceiptYears:           domain.RetainReceiptYears,
		},
		ExcerptLength: domain.ExcerptLength,
		SessionCookie: cfg.Session.Cookie,
	}
}

// Render renders the legal page name in lang as HTML.
func Render(ctx context.Context, lang, name string) (string, error) {
	return legal.Render(resources.Legal, lang, name, PageFor(ctx, lang))
}

// CheckStubs refuses to start production while a legal page is still a
// stub (its source starts with the stub marker), unless LEGAL_ALLOW_STUBS
// is true: for staging and deploy tests, never for the public app.
func CheckStubs(env *config.Env, app config.App) error {
	if app.Env != config.Production || env.Bool("LEGAL_ALLOW_STUBS", false) {
		return nil
	}
	if stubs := legal.Stubs(resources.Legal); len(stubs) > 0 {
		return errors.New("config: the legal pages " + strings.Join(stubs, ", ") +
			" are still stubs: write them (docs/how-to/legal.md), or set LEGAL_ALLOW_STUBS=true outside the public production app")
	}

	return nil
}

// Title is a legal page's title in lang.
func Title(lang, name string) string {
	return legal.Title(resources.Legal, lang, name)
}

// LocaleCookie is the cookie the language switch sets: a year, readable by
// the server only.
func LocaleCookie(lang string) *http.Cookie {
	return cookie.New(Cookie, lang, 365*domain.Day)
}

// TermsUpdate is what the banner about new terms shows a signed-in person
// who accepted an older version (or none, from before the terms existed).
type TermsUpdate struct {
	Version  string `json:"version"`
	Changes  string `json:"changes"`
	Blocking bool   `json:"blocking"`
}

// PendingTerms returns the banner's data when the person hasn't accepted
// the current terms, nil when they have.
func PendingTerms(ctx context.Context, accepted *string) *TermsUpdate {
	current := legal.CurrentTerms
	if accepted != nil && *accepted == current.Version {
		return nil
	}

	return &TermsUpdate{Version: current.Version, Changes: current.Changes[Lang(ctx)], Blocking: current.Blocking}
}

// RequireTerms sends a signed-in person who hasn't accepted blocking terms
// (a change to the paid terms) to the terms first, where they can accept
// them. With the current terms not blocking, it lets everything through:
// the banner asks without blocking.
type RequireTerms struct {
	// Accepted returns the version the signed-in person accepted, and
	// whether someone is signed in.
	Accepted func(r *web.Request) (*string, bool)
}

// termsOpen are the paths a person who must accept new terms can still
// reach, and the installed app's files: a browser refuses a redirected
// service worker.
var termsOpen = []string{"/terms", "/privacy", "/impressum", "/contact", "/logout", "/locale", "/settings",
	"/manifest.webmanifest", "/sw.js", "/offline"}

func (m RequireTerms) Handle(r *web.Request, next web.Next) *web.Response {
	if !legal.CurrentTerms.Blocking {
		return next(r)
	}
	accepted, signedIn := m.Accepted(r)
	if !signedIn || PendingTerms(r, accepted) == nil {
		return next(r)
	}
	for _, open := range termsOpen {
		if r.URL.Path == open || strings.HasPrefix(r.URL.Path, open+"/") {
			return next(r)
		}
	}

	return web.Redirect("/terms")
}
