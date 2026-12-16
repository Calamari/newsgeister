// Package stream shows a person's ranked stream of stories, a block at a
// time.
package stream

import (
	"context"
	"sync"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/digest"
	core "app/internal/digest"
	"app/internal/domain"
	"app/models"
	"app/services"
	"app/stream"
)

// welcomeSuggestions is how many popular sources the welcome names. More
// than the Sources page's two: the welcome names none until the catalogue
// has this many to suggest, so a thin catalogue isn't presented as popular.
const welcomeSuggestions = 3

// Block is one Mosaic block of the stream.
type Block struct {
	Page    int            `json:"page"`
	Stories []stream.Story `json:"stories"`
}

func Index(r *web.Request) *web.Response {
	page := domain.PageNumber(r.URL.Query().Get("page"), stream.LastPage)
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

	// Asked by both the empty stream and its welcome, so once.
	hasSources := sync.OnceValues(func() (bool, error) {
		if served.Total > 0 {
			return true, nil
		}

		return services.From(r).Store.HasSubscriptions(r, user.ID)
	})

	return inertia.Render("Stream/Index", inertia.Props{
		"blocks":  inertia.Merge(blocks).MatchOn("page"),
		"page":    page,
		"hasMore": served.HasMore,
		"total":   served.Total,
		"unread":  served.Unread,
		// Only the empty stream needs to know whether there are sources.
		"hasSources": inertia.Lazy(func(context.Context) (bool, error) {
			return hasSources()
		}),
		// A few catalogue sources the welcome names, for a person who
		// follows none yet.
		"popular": inertia.Lazy(func(ctx context.Context) ([]string, error) {
			names := []string{}
			if has, err := hasSources(); has || err != nil {
				return names, err
			}
			sources, err := services.From(ctx).Store.SuggestedSources(ctx, user.ID, date.Now(ctx), welcomeSuggestions)
			for _, source := range sources {
				names = append(names, source.Title)
			}

			return names, err
		}),
		// The one-time card that offers The Digest: until the person
		// answers it or saves the Settings section, above a stream with
		// stories.
		"digestOffer": inertia.Lazy(func(ctx context.Context) (bool, error) {
			if served.Total == 0 || page > 1 || !user.Entitlements(ctx).MorningDigest {
				return false, nil
			}
			_, asked, err := digest.Current(ctx, user.ID)

			return !asked, err
		}),
		// The times the card offers, on the page that can show it.
		"digestTimes": inertia.Lazy(func(ctx context.Context) ([]string, error) {
			if served.Total == 0 || page > 1 {
				return nil, nil
			}

			return core.Clocks(), nil
		}),
		"showWhyEverywhere": !user.StreamSettings().HideWhyOnSmallTiles,
		// The chosen style when the plan includes it, else Mosaic; the
		// stories and their order are the same in every style.
		"presentation": user.Entitlements(r).Presentation(user.StreamSettings().Presentation),
	})
}
