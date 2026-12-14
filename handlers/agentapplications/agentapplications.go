// Package agentapplications applies one of the agent's proposals: only the
// person's Apply turns a proposal into a rule or an action.
package agentapplications

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/agent"
	"app/internal/rules"
	"app/legal"
	"app/models"
)

type Application struct {
	Message   int64 `json:"message"`
	Proposal  int   `json:"proposal"`
	Confirmed bool  `json:"confirmed"`
}

func (f *Application) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Message, rule.Required, rule.Min(int64(1))),
		rule.Field(&f.Proposal, rule.Min(0), rule.Max(10)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Application]()
	if err != nil {
		return web.Fail(err)
	}

	err = agent.Apply(r, models.CurrentUser(r), form.Message, form.Proposal, form.Confirmed)
	if problems, ok := errors.AsType[rules.Problems](err); ok {
		translated := make([]string, len(problems))
		for i, problem := range problems {
			translated[i] = legal.Translate(r, problem)
		}
		return web.Invalid("proposal", strings.Join(translated, " "))
	}
	switch {
	case errors.Is(err, agent.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, agent.ErrNeedsConfirmation):
		return web.Invalid("proposal", "Please confirm this first.")
	case err != nil:
		return web.Fail(err)
	}

	return web.Back()
}
