// Package opengraph gives the pages people see signed out the tags that link
// previews read (Open Graph and Twitter cards), so a link to NewsGeister
// shared in a chat or a post shows its name, a line about it and a picture
// (docs/how-to/link-previews.md). The tags are rendered on the server: link
// previews don't run JavaScript.
package opengraph

import (
	"context"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/web"

	applegal "app/legal"
	"app/models"
)

// Image is the preview picture, drawn by scripts/make-social-image.mjs.
const Image = "/social.png"

// Description is the line about NewsGeister in the request's language, for
// link previews and the installed app's manifest.
func Description(ctx context.Context) string {
	return applegal.Pick(ctx,
		"The news you follow, without the noise: your own sources in one calm stream.",
		"Die Nachrichten, denen du folgst, ohne das Rauschen: deine eigenen Quellen in einem ruhigen Stream.")
}

// Guests adds the preview tags to every page of someone who is not signed
// in. Signed-in pages are private, and a link to one opens the sign-in page
// for anyone else, so they get none.
type Guests struct{}

func (Guests) Handle(r *web.Request, next web.Next) *web.Response {
	if models.CurrentUser(r) != nil {
		return next(r)
	}

	cfg := config.From(r).App
	meta := map[string]string{"og:locale": applegal.Pick(r, "en_US", "de_DE")}
	// A page whose address holds a token or code (password reset, invite,
	// opt-out) doesn't repeat it, and an error page has no address of its own.
	if route := r.Route().URI; route != "" && !strings.Contains(route, "{") {
		// The host the page was asked for, as head uses for the picture.
		meta["og:url"] = r.Root() + r.URL.Path
	}
	if title := title(r); title != "" {
		meta["og:title"] = title + " · " + cfg.Name
	}

	head.Merge(r, head.Head{
		Type:        "website",
		SiteName:    cfg.Name,
		Description: Description(r),
		TwitterCard: "summary_large_image",
		Images: []head.Image{{
			URL:    Image,
			Alt:    applegal.Pick(r, "The NewsGeister ghost reading a newspaper", "Der NewsGeister-Geist liest Zeitung"),
			Width:  1200,
			Height: 630,
		}},
		Meta: meta,
	})

	return next(r)
}

// title is the page's own title as its screen shows it, for the pages worth
// sharing; other pages (and the landing page) preview as the app's name.
func title(r *web.Request) string {
	route := r.Route().Name
	if page, ok := strings.CutPrefix(route, "legal."); ok {
		return applegal.Title(applegal.Lang(r), page)
	}
	titles := map[string][2]string{
		"login":            {"Sign in", "Anmelden"},
		"register":         {"Sign up", "Registrieren"},
		"password.request": {"Reset your password", "Passwort zurücksetzen"},
		"contact.show":     {"Contact", "Kontakt"},
		"reports.create":   {"Report content", "Inhalt melden"},
	}
	if t, ok := titles[route]; ok {
		return applegal.Pick(r, t[0], t[1])
	}

	return ""
}
