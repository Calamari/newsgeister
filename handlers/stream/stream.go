// Package stream shows a person's ranked stream of stories, a block at a
// time.
package stream

import (
	"context"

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

	served, err := stream.Serve(r, user, page)
	if err != nil {
		return web.Fail(err)
	}
	blocks := []Block{}
	if len(served.Entries) > 0 {
		stories, err := stream.Stories(r, user, served.Entries)
		if err != nil {
			return web.Fail(err)
		}
		blocks = append(blocks, Block{Page: page, Stories: stories})
	}

	return inertia.Render("Stream/Index", inertia.Props{
		"blocks":  inertia.Merge(blocks).MatchOn("page"),
		"page":    page,
		"hasMore": served.HasMore,
		"total":   served.Total,
		"unread":  served.Unread,
		// Only the empty stream needs to know whether there are sources.
		"hasSources": inertia.Lazy(func(ctx context.Context) (bool, error) {
			if served.Total > 0 {
				return true, nil
			}

			return services.From(ctx).Store.HasSubscriptions(ctx, user.ID)
		}),
		"showWhyEverywhere": !user.StreamSettings().HideWhyOnSmallTiles,
	})
}
