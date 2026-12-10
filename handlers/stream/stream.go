// Package stream shows a person's ranked stream of stories, a block at a
// time.
package stream

import (
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/stream"
)

type Filter struct {
	Page int `json:"page"`
}

// Block is one Mosaic block of the stream.
type Block struct {
	Page    int            `json:"page"`
	Stories []stream.Story `json:"stories"`
}

func Index(r *web.Request) *web.Response {
	filter, err := r.Query[Filter]()
	if err != nil {
		return web.Fail(err)
	}
	page := max(1, filter.Page)
	user := models.CurrentUser(r)

	ranking, err := stream.ForVisit(r, user, stream.Visit(r, page == 1))
	if err != nil {
		return web.Fail(err)
	}
	blocks := []Block{}
	if entries := ranking.Block(page - 1); len(entries) > 0 {
		stories, err := stream.Stories(r, user, entries)
		if err != nil {
			return web.Fail(err)
		}
		blocks = append(blocks, Block{Page: page, Stories: stories})
	}
	sources, _, err := services.From(r).Store.SubscriptionCounts(r, user.ID, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Stream/Index", inertia.Props{
		"blocks":            inertia.Merge(blocks).MatchOn("page"),
		"page":              page,
		"hasMore":           page < ranking.Blocks(),
		"total":             ranking.Total,
		"unread":            ranking.Unread,
		"sources":           sources,
		"showWhyEverywhere": !user.StreamSettings().HideWhyOnSmallTiles,
	})
}
