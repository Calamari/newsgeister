package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/admin"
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
	})

	if cfg.App.Env == config.Local {
		route.Get("/dev/components", devcomponents.Index).Name("dev.components.index")
	}

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
