// Package adminexpanderversions saves an expander's script as a new draft
// version. A version runs only once an admin tried it on a page and
// switched it on (adminexpanderactivations).
package adminexpanderversions

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/internal/ingest/expand"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
)

type Version struct {
	Script string `json:"script"`
	Note   string `json:"note"`
}

func (f *Version) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Script, rule.Required, rule.Max(50_000)),
		rule.Field(&f.Note, rule.Max(1000)),
	)
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Version]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	if _, err := st.ExpanderSummary(r, id); errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	if err := expand.Check(form.Script); err != nil {
		var scriptErr *expand.Error
		if errors.As(err, &scriptErr) {
			return web.Invalid("script", legal.Pick(r, "The script doesn’t run: ", "Das Skript läuft nicht: ")+scriptErr.Msg)
		}
		return web.Fail(err)
	}
	admin := models.CurrentUser(r).ID
	version, err := st.AddExpanderVersion(r, store.NewExpanderVersion{ExpanderID: id, Script: form.Script, Note: form.Note, By: &admin})
	if err != nil {
		return web.Fail(err)
	}
	slog.InfoContext(r, "An admin saved an expander version.", "admin", models.CurrentUser(r).Handle, "expander", id, "version", version)
	inertia.Flash(r, "version", version)
	inertia.Flash(r, "toast", legal.Pick(r, "Saved as a draft. Try it on a page, then switch it on.", "Als Entwurf gespeichert. Probier ihn an einer Seite aus und schalte ihn dann ein."))

	return web.Back()
}
