// Package digestlinks serves the story links of the morning digest email.
// A link is signed for one person and story and works for 14 days, signed
// in or out: it records an open for that person (meta.from = digest) and
// sends them to the article. A forged link finds nothing. These lead to
// the article but record nothing:
//
//   - an expired link, or one opened while someone else is signed in;
//   - a link of a person who deleted their account;
//   - a HEAD or OPTIONS request (link previews and scanners);
//   - a burst: three or more links of one digest within two seconds (a
//     mail scanner following every link), whose opens are taken back;
//   - a client over 120 links a minute.
package digestlinks

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/digest"
	"app/models"
	"app/services"
)

// perClient is how many story links one client (address) may open in a
// minute and still have them counted.
var perClient = rate.PerMinute(120)

func Show(r *web.Request) *web.Response {
	link, ok := digest.Keys(r).ParseToken(r.PathValue("token"))
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	url, ok, err := services.From(r).Store.ArticleURL(r, link.ItemID)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	redirect := web.Redirect(url).WithHeader("Referrer-Policy", "no-referrer").WithHeader("X-Robots-Tag", "noindex")

	now := date.Now(r)
	if r.Method != http.MethodGet || !now.Before(link.Expires) {
		return redirect
	}
	if user := models.CurrentUser(r); user != nil && user.ID != link.UserID {
		return redirect
	}
	if _, err := rate.Attempt(r, "digest-links|ip:"+r.IP(), perClient); err != nil {
		var over *rate.TooManyAttemptsError
		if errors.As(err, &over) {
			return redirect
		}
		slog.ErrorContext(r, "Counting a story link's open failed.", "error", err)
		return redirect
	}
	if _, err := digest.RecordOpen(r, link, now); err != nil {
		// The reader still gets the article; only the count is lost.
		slog.ErrorContext(r, "Recording a story link's open failed.", "error", err)
	}

	return redirect
}
