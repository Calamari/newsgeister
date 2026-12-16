package bootstrap

import (
	"context"
	"errors"
	"html/template"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/billing"
	"app/bounces"
	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/doctor"
	"app/internal/domain"
	"app/legal"
	"app/listeners"
	"app/mailers"
	"app/models"
	"app/monitoring"
	"app/opengraph"
	"app/privacy"
	"app/queues"
	"app/resources"
	"app/routes"
	"app/security"
	"app/services"
)

func Options() laravel.Options {
	options := laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Bare:     routes.Webhooks,
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Behind Caddy (deploy/compose.yml): its X-Forwarded-* headers
			// give the visitor's address and https.
			m.Proxies = trustedProxies
			headers := security.For(cfg)
			headers.ReportTo = func(ctx context.Context) string { return services.From(ctx).Tracking.BrowserOrigin }
			m.Global.Append(monitoring.Requests{}, headers)
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(privacy.Deleting{})
			m.Web.Append(legal.Locale{})
			// Link previews of the signed-out pages (docs/how-to/link-previews.md).
			m.Web.Append(opengraph.Guests{})
			m.Web.Append(legal.RequireTerms{Accepted: func(r *web.Request) (*string, bool) {
				if u := models.CurrentUser(r); u != nil {
					return u.TermsVersion, true
				}
				return nil, false
			}})

			// The CSRF check runs inside the Inertia middleware, so a failed
			// check renders the Error page (419) in the page's language.
			m.Web.Remove(middleware.ValidateCSRFToken{})
			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
			m.Web.Append(security.ExpiredPage{}, middleware.ValidateCSRFToken{})
		},
		Views: resources.Views,
		// <html lang> is the language the page is written in: the guest
		// pages follow the request's language, the others are English.
		ViewFuncs: func(ctx context.Context) template.FuncMap {
			return template.FuncMap{"pageLang": legal.PageLang, "themeColor": func() string { return resources.ThemeColor },
				"appName": func() string { return config.From(ctx).App.Name }}
		},
		// Invite addresses are other people's: an invalid recommend form
		// must not keep them in the session as old input.
		Errors: web.Errors{DontFlash: []string{"emails"}, Report: monitoring.Report, Render: legal.TranslateErrors},
		// Log lines are redacted, and errors go to SENTRY_DSN when it is set
		// (docs/how-to/monitoring.md).
		LogHandler: monitoring.Tracking,
		Ticks:      monitoring.Ticks,

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      queues.Jobs,

		Services: laravel.BuildServices(services.New),
		Configure: func(cfg *config.Config, env *config.Env) {
			trustedProxies = env.List("TRUSTED_PROXIES")
			services.ConfigureApp(cfg, env)
			services.ConfigureBackups(cfg, env)
			mailers.Configure(cfg, env)
			security.Configure(cfg)
		},
		Register: func(app *laravel.Registrar) error {
			return errors.Join(
				mailers.Register(app, mailers.Hooks{Hold: hold, Sent: bounces.Sent, Kind: bounces.Kind}),
				services.CheckKeys(app.Env(), app.Config().App),
				services.CheckQueue(app.Config()),
				services.CheckMailHooks(app.Env()),
				services.CheckBackups(app.Env(), app.Config()),
				services.CheckBilling(app.Env(), app.Config().App),
				services.CheckLegal(app.Env(), app.Config().App),
				legal.CheckStubs(app.Env(), app.Config().App),
			)
		},
	}
	if doctor.Requested(os.Args) {
		doctor.Prepare(&options, os.Args)
	}

	return options
}

// trustedProxies are the proxies whose X-Forwarded-* headers count
// (TRUSTED_PROXIES: addresses, networks, or * for whichever proxy calls).
var trustedProxies []string

// hold says why an email must not go out: to a deleted account, or to an
// address that bounced or complained.
func hold(ctx context.Context, email *mail.Email) string {
	if privacy.Undeliverable(ctx, email) {
		return "the address belongs to a deleted account"
	}

	return bounces.Hold(ctx, email)
}

// sharedUser is the signed-in person as every page sees it: the handle and
// role, never the email.
type sharedUser struct {
	ID      int64  `json:"id"`
	Handle  string `json:"handle"`
	IsAdmin bool   `json:"isAdmin"`
	// Paid is the plan; what the plan allows is checked on the server,
	// never from this.
	Paid bool `json:"paid"`
	// CanUpgrade shows the Upgrade link: not on the paid plan, not with a
	// subscription that hasn't ended, not while a Checkout is processed.
	CanUpgrade bool `json:"canUpgrade"`
}

func share(r *web.Request) (inertia.Props, error) {
	var user *sharedUser
	var terms *legal.TermsUpdate
	unread := 0
	if u := models.CurrentUser(r); u != nil {
		user = &sharedUser{ID: u.ID, Handle: u.Handle, IsAdmin: u.IsAdmin, Paid: u.CurrentPlan(r) == domain.PlanPaid}
		canUpgrade, err := billing.CanUpgrade(r, u)
		if err != nil {
			return nil, err
		}
		user.CanUpgrade = canUpgrade
		terms = legal.PendingTerms(r, u.TermsVersion)
		if u.HasVerifiedEmail() {
			// The count beside Friends in the navigation.
			n, err := services.From(r).Store.UnreadCount(r, u.ID)
			if err != nil {
				return nil, err
			}
			unread = n
		}
	}

	var tracking *services.Tracking
	if t := services.From(r).Tracking; t.BrowserDSN != "" {
		tracking = &t
	}

	return inertia.Props{
		"errorTracking": tracking,
		"name":          config.From(r).App.Name,
		"status":        r.Session().Get("status"),
		"auth":          inertia.Props{"user": user},
		"friendsUnread": unread,
		"locale":        legal.Lang(r),
		"termsUpdate":   terms,
	}, nil
}
