// Package rules is Your rules: the person's rules, each with what it did,
// to rename, turn on or off, or delete. Rules are made with the agent.
package rules

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/agent"
	"app/internal/rules"
	"app/models"
	"app/services"
	"app/stream"
)

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)

	return inertia.Render("Rules/Index", inertia.Props{
		"rules": func(ctx context.Context) ([]agent.RuleRow, error) { return agent.RuleRows(ctx, user) },
		"ruleCounts": inertia.Defer(func(ctx context.Context) (map[int64]agent.RuleCount, error) {
			return agent.RuleCounts(ctx, user)
		}).Rescue(),
	})
}

// Change renames a rule or turns it on or off; a field left out stays.
type Change struct {
	Name    *string `json:"name"`
	Enabled *bool   `json:"enabled"`
}

func (f *Change) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Max(rules.MaxNameLength)),
	)
}

func Update(r *web.Request) *web.Response {
	id, err := r.PathInt("rule")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Change]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Name != nil {
		name := strings.TrimSpace(*form.Name)
		if name == "" {
			return web.Invalid("name", "The rule needs a name.")
		}
		form.Name = &name
	}
	user := models.CurrentUser(r)

	found, err := services.From(r).Store.UpdateRule(r, user.ID, int64(id), form.Name, form.Enabled)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	if err := stream.Forget(r, user.ID); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("rule")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	user := models.CurrentUser(r)

	found, err := services.From(r).Store.DeleteRule(r, user.ID, int64(id))
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}
	if err := stream.Forget(r, user.ID); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
