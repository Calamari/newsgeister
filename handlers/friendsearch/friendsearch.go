// Package friendsearch finds people by the start of their handle: handles
// only, with their count of public recommendations and nothing else.
package friendsearch

import (
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/social"
)

type Query struct {
	Q string `json:"q"`
}

type results struct {
	Results []store.SearchResult `json:"results"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[Query]()
	if err != nil {
		return web.Fail(err)
	}
	prefix := domain.NormalizeHandle(strings.TrimSpace(query.Q))
	user := models.CurrentUser(r)
	if !social.AllowOwn(r, policy.Search(user.ID)) {
		return web.Abort(http.StatusNotFound)
	}
	found := []store.SearchResult{}
	if len([]rune(prefix)) >= domain.HandleSearchMin {
		found, err = services.From(r).Store.SearchHandles(r, user.ID, prefix, domain.HandleSearchMax)
		if err != nil {
			return web.Fail(err)
		}
	}
	shown := []store.SearchResult{}
	for _, f := range found {
		if social.Allow(r, policy.FindInSearch(f.Relation)) {
			shown = append(shown, f)
		}
	}
	return web.JSON(results{Results: shown})
}
