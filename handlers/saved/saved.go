// Package saved lists the stories a person saved, last saved first.
package saved

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/models"
	"app/services"
	"app/stream"
)

type Block struct {
	Page    int            `json:"page"`
	Stories []stream.Story `json:"stories"`
}

func Index(r *web.Request) *web.Response {
	page := domain.PageNumber(r.URL.Query().Get("page"), stream.LastPage)
	user := models.CurrentUser(r)

	ids, total, err := services.From(r).Store.SavedItems(r, user.ID, stream.BlockSize, (page-1)*stream.BlockSize)
	if err != nil {
		return web.Fail(err)
	}
	entries := make([]stream.Entry, len(ids))
	for i, id := range ids {
		entries[i] = stream.Entry{ID: id}
	}
	blocks := []Block{}
	if len(entries) > 0 {
		stories, err := stream.Stories(r, user, entries)
		if err != nil {
			return web.Fail(err)
		}
		blocks = append(blocks, Block{Page: page, Stories: stories})
	}

	return inertia.Render("Stream/Saved", inertia.Props{
		"blocks":  inertia.Merge(blocks).MatchOn("page"),
		"page":    page,
		"hasMore": page*stream.BlockSize < total,
		"total":   total,
	})
}
