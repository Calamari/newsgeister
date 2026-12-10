// Package adminevalruns lists eval runs and compares two side by side.
package adminevalruns

import (
	"database/sql"
	"errors"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/store"
	"app/services"
)

type Compare struct {
	// A and B are the runs to compare.
	A int64 `json:"a"`
	B int64 `json:"b"`
}

// comparedRun is a run with its per-entry results.
type comparedRun struct {
	store.RunSummary
	Results []store.RunResult `json:"results"`
}

func Index(r *web.Request) *web.Response {
	compare, err := r.Query[Compare]()
	if err != nil {
		return web.Fail(err)
	}

	st := services.From(r).Store
	runs, err := st.EvalRuns(r, 100)
	if err != nil {
		return web.Fail(err)
	}

	compared := []comparedRun{}
	for _, id := range []int64{compare.A, compare.B} {
		if id == 0 {
			continue
		}
		run, err := st.EvalRun(r, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return web.Fail(err)
		}
		results, err := st.EvalRunResults(r, id)
		if err != nil {
			return web.Fail(err)
		}
		compared = append(compared, comparedRun{RunSummary: run, Results: results})
	}

	return inertia.Render("Admin/Eval/Runs/Index", inertia.Props{
		"runs":     runs,
		"compared": compared,
		"now":      date.Now(r),
	})
}
