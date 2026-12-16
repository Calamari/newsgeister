// Package adminlabeltexts lets admins correct a label's title and
// description in each of the app's languages. English is the label's own
// (its description is what the labeller reads, so only the title changes
// here); an admin's translation is never overwritten by the translation
// job. Deleting a translation has the job write it again.
package adminlabeltexts

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/legal"
	"app/internal/rules"
	"app/internal/store"
	"app/internal/text"
	"app/jobs"
	applegal "app/legal"
	"app/services"
)

type Text struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (f *Text) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(rules.MaxLabelTitle)),
		rule.Field(&f.Description, rule.Max(400)),
	)
}

// Update stores the admin's title and description in the language. A new
// English title has the other languages' machine translations written
// again.
func Update(r *web.Request) *web.Response {
	label, language, resp := target(r)
	if resp != nil {
		return resp
	}
	form, err := r.Validate[Text]()
	if err != nil {
		return web.Fail(err)
	}
	title, ok := rules.LabelTitle(form.Title)
	if !ok {
		return web.Invalid("title", "A title is plain words, without links.")
	}
	description := strings.TrimSpace(domain.CleanText(form.Description))
	st := services.From(r).Store
	if language == text.Source {
		// The new title and the removal of the old one's translations go
		// together, with the job that writes them again.
		err := db.Transaction(r, func(ctx context.Context) error {
			changed, err := st.SetLabelTitle(ctx, label.ID, title)
			if err != nil || !changed {
				return err
			}
			_, err = queue.Dispatch(ctx, jobs.TranslateLabel{LabelID: label.ID})
			return err
		})
		if err != nil {
			return web.Fail(err)
		}
	} else {
		if description == "" {
			return web.Invalid("description", "A translation needs a description.")
		}
		_, err := st.SaveLabelTranslation(r, label.ID, store.LabelText{
			Language: language, Title: title, Description: description, WrittenBy: store.WrittenByAdmin,
		}, "")
		if err != nil {
			return web.Fail(err)
		}
	}
	inertia.Flash(r, "toast", applegal.Pick(r, "Label text saved.", "Label-Text gespeichert."))

	return web.Back()
}

// Destroy removes the translation into the language and has the
// translation job write it again.
func Destroy(r *web.Request) *web.Response {
	label, language, resp := target(r)
	if resp != nil {
		return resp
	}
	if language == text.Source {
		return web.Abort(http.StatusNotFound)
	}
	if err := services.From(r).Store.DeleteLabelTranslation(r, label.ID, language); err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, jobs.TranslateLabel{LabelID: label.ID}); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", applegal.Pick(r, "The translation is being written again.", "Die Übersetzung wird neu geschrieben."))

	return web.Back()
}

// target is the label and language of the request; a merged label's texts
// don't change any more.
func target(r *web.Request) (store.LabelInfo, string, *web.Response) {
	id, err := r.PathInt("label")
	if err != nil {
		return store.LabelInfo{}, "", web.Abort(http.StatusNotFound)
	}
	language := r.PathValue("language")
	if !slices.Contains(legal.Languages, language) {
		return store.LabelInfo{}, "", web.Abort(http.StatusNotFound)
	}
	label, found, err := services.From(r).Store.LabelByID(r, int64(id))
	if err != nil {
		return store.LabelInfo{}, "", web.Fail(err)
	}
	if !found || label.MergedInto != "" {
		return store.LabelInfo{}, "", web.Abort(http.StatusNotFound)
	}

	return label, language, nil
}
