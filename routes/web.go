package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/admin"
	"app/handlers/admincosts"
	"app/handlers/admineval"
	"app/handlers/adminevalentries"
	"app/handlers/adminevalitems"
	"app/handlers/adminevalruns"
	"app/handlers/adminsourcefetches"
	"app/handlers/adminsources"
	"app/handlers/devcomponents"
	"app/handlers/welcome"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	route.Prefix("/admin").Name("admin.").Middleware(admin.BasicAuth{}).Group(func(route *routing.Router) {
		route.Get("/sources", adminsources.Index).Name("sources.index")
		route.Get("/sources/{source}", adminsources.Show).Name("sources.show")
		route.Post("/sources/{source}/fetches", adminsourcefetches.Store).Name("sources.fetches.store")

		route.Get("/eval", admineval.Index).Name("eval.index")
		route.Get("/eval/items/{item}", adminevalitems.Show).Name("eval.items.show")
		route.Get("/eval/entries", adminevalentries.Index).Name("eval.entries.index")
		route.Post("/eval/entries", adminevalentries.Store).Name("eval.entries.store")
		route.Get("/eval/entries/{entry}/edit", adminevalentries.Edit).Name("eval.entries.edit")
		route.Put("/eval/entries/{entry}", adminevalentries.Update).Name("eval.entries.update")
		route.Delete("/eval/entries/{entry}", adminevalentries.Destroy).Name("eval.entries.destroy")
		route.Get("/eval/runs", adminevalruns.Index).Name("eval.runs.index")
		route.Get("/costs", admincosts.Index).Name("costs.index")
	})

	if cfg.App.Env == config.Local {
		route.Get("/dev/components", devcomponents.Index).Name("dev.components.index")
	}

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
