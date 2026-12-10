// Package admincosts shows what model calls cost, per day, task and model.
package admincosts

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/services"
)

const days = 30

func Index(r *web.Request) *web.Response {
	now := date.Now(r)
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	rows, err := services.From(r).Store.Costs(r, since)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Costs/Index", inertia.Props{
		"rows":     rows,
		"days":     days,
		"disabled": services.From(r).AI.Gateway.Disabled,
	})
}
