// Package adminlabelmerges merges one label into another: rules and
// the stories' labels move to the label kept, for good.
package adminlabelmerges

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/jobs"
	"app/services"
	"app/stream"
)

type Merge struct {
	Into string `json:"into"`
}

func (f *Merge) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Into, rule.Required, rule.Max(40)))
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("label")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Merge]()
	if err != nil {
		return web.Fail(err)
	}
	st := services.From(r).Store
	from, found, err := st.LabelByID(r, int64(id))
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	if from.MergedInto != "" {
		return web.Invalid("into", "This label was merged already.")
	}
	into, found, err := st.Label(r, form.Into)
	if err != nil {
		return web.Fail(err)
	}
	if !found || !into.Active || into.ID == from.ID {
		return web.Invalid("into", "Choose another active label to merge into.")
	}
	if from.Rubric {
		return web.Invalid("into", "The rubric's own labels can't be merged away.")
	}

	users, err := st.RulesUsingLabel(r, from.Key)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error { return st.MergeLabel(ctx, from, into) })
	if err != nil {
		return web.Fail(err)
	}
	for _, user := range users {
		if err := stream.Forget(r, user); err != nil {
			return web.Fail(err)
		}
	}
	if err := jobs.LabelsChanged(r, true); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
