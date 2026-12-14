// Package friends is the Friends page: friend cards, the recommendations sent
// to you, the combined friends' feed (paid), requests, invites and the handle
// search; and ending a friendship.
package friends

import (
	"context"
	"net/http"
	"sync"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/billing"
	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
	"app/social"
)

// Page sizes, and the last page of each list: the friends' feed stops
// at FeedPages ("That's all for now"); the others are clamped far past
// what anyone has.
const (
	inboxSize   = 10
	feedSize    = 10
	friendsSize = 12

	FeedPages = 50
	lastPage  = 1000
)

// InviteLink is an open copied link; its address is shown once, when made.
type InviteLink struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// SavedStory is a story the invite form may recommend.
type SavedStory struct {
	ID    int64  `json:"value"`
	Title string `json:"label"`
}

func Index(r *web.Request) *web.Response {
	query := r.URL.Query()
	user := models.CurrentUser(r)
	st := services.From(r).Store
	self := policy.Relation{Viewer: user.ID, Owner: user.ID}
	if !social.AllowOwn(r, policy.OwnSocial(self)) {
		return web.Abort(http.StatusNotFound)
	}
	entitled := user.Entitlements(r)
	paid := entitled.FriendsFeed
	inboxPage := domain.PageNumber(query.Get("inbox"), lastPage)
	feedPage := domain.PageNumber(query.Get("feed"), FeedPages)
	friendsPage := domain.PageNumber(query.Get("friends"), lastPage)

	// The inbox is read once for both of its props; opening the page opens
	// what it shows, so the unread count drops.
	loadInbox := sync.OnceValues(func() (listPart, error) {
		rows, err := st.Inbox(r, user.ID, inboxSize+1, (inboxPage-1)*inboxSize)
		if err != nil {
			return listPart{}, err
		}
		part := listPart{more: len(rows) > inboxSize && inboxPage < lastPage}
		rows = rows[:min(len(rows), inboxSize)]
		if part.cards, err = social.Cards(r, user, rows, social.ListInbox); err != nil {
			return part, err
		}
		unread := []int64{}
		for _, row := range rows {
			if row.Unread {
				unread = append(unread, row.ID)
			}
		}

		return part, st.MarkRead(r, user.ID, unread)
	})

	// The combined feed (paid), also read once for both of its props.
	loadFeed := sync.OnceValues(func() (listPart, error) {
		if !social.AllowOwn(r, policy.SeeCombinedFeed(self, entitled)) {
			return listPart{cards: []social.Card{}}, nil
		}
		rows, err := st.FriendsFeed(r, user.ID, feedSize+1, (feedPage-1)*feedSize)
		if err != nil {
			return listPart{}, err
		}
		part := listPart{more: len(rows) > feedSize && feedPage < FeedPages}
		part.cards, err = social.Cards(r, user, rows[:min(len(rows), feedSize)], social.ListFeed)

		return part, err
	})

	return inertia.Render("Friends/Index", inertia.Props{
		"paid": paid,
		// For the teaser's Upgrade button on the free plan (hidden while a
		// subscription is live or a first payment is processed).
		"billing": func(ctx context.Context) (*billing.View, error) {
			if paid {
				return nil, nil
			}
			v, err := billing.ViewFor(ctx, user)
			return &v, err
		},
		"friends": func(ctx context.Context) (map[string]any, error) {
			list, total, err := st.Friends(ctx, user.ID, friendsSize, (friendsPage-1)*friendsSize)
			more := friendsPage*friendsSize < total && friendsPage < lastPage
			return map[string]any{"list": list, "total": total, "page": friendsPage, "more": more}, err
		},
		"inbox": inertia.Merge(func(context.Context) ([]social.Card, error) {
			part, err := loadInbox()
			return part.cards, err
		}).MatchOn("id"),
		"inboxPage": inboxPage,
		// The shared count, again after the inbox was marked read.
		"friendsUnread": func(ctx context.Context) (int, error) {
			if _, err := loadInbox(); err != nil {
				return 0, err
			}
			return st.UnreadCount(ctx, user.ID)
		},
		"inboxMore": func(context.Context) (bool, error) {
			part, err := loadInbox()
			return part.more, err
		},
		"feed": inertia.Merge(func(context.Context) ([]social.Card, error) {
			part, err := loadFeed()
			return part.cards, err
		}).MatchOn("id"),
		"feedPage":  feedPage,
		"feedPages": FeedPages,
		"feedMore": func(context.Context) (bool, error) {
			part, err := loadFeed()
			return part.more, err
		},
		"requests": func(ctx context.Context) (map[string][]store.Person, error) {
			incoming, err := st.IncomingRequests(ctx, user.ID, 50)
			if err != nil {
				return nil, err
			}
			sent, err := st.SentRequests(ctx, user.ID, 50)
			return map[string][]store.Person{"incoming": incoming, "sent": sent}, err
		},
		"inviteLinks": func(ctx context.Context) ([]InviteLink, error) {
			return inviteLinks(ctx, user.ID)
		},
		"maxInviteLinks": domain.MaxOpenInviteLinks,
		"savedStories": func(ctx context.Context) ([]SavedStory, error) {
			return savedStories(ctx, user.ID)
		},
	})
}

// listPart is a page of cards and whether more follow.
type listPart struct {
	cards []social.Card
	more  bool
}

func inviteLinks(ctx context.Context, userID int64) ([]InviteLink, error) {
	invites, err := services.From(ctx).Store.OpenInviteLinks(ctx, userID)
	links := make([]InviteLink, len(invites))
	for i, inv := range invites {
		links[i] = InviteLink{ID: inv.ID, CreatedAt: inv.CreatedAt, ExpiresAt: inv.ExpiresAt}
	}

	return links, err
}

func savedStories(ctx context.Context, userID int64) ([]SavedStory, error) {
	st := services.From(ctx).Store
	ids, _, err := st.SavedItems(ctx, userID, 20, 0)
	if err != nil || len(ids) == 0 {
		return []SavedStory{}, err
	}
	titles, err := st.ItemTitles(ctx, ids)
	stories := []SavedStory{}
	for _, id := range ids {
		if t, ok := titles[id]; ok {
			stories = append(stories, SavedStory{ID: id, Title: t})
		}
	}

	return stories, err
}

// Destroy ends a friendship. The other person keeps what is already in
// their inbox.
func Destroy(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	rel, ok, err := social.Target(r, user.ID, r.PathValue("handle"))
	if err != nil {
		return web.Fail(err)
	}
	if !social.Allow(r, ok && rel.Friends) {
		return web.Abort(http.StatusNotFound)
	}
	err = social.Locked(r, user.ID, rel.Owner, func(ctx context.Context, st *store.Store) error {
		_, err := st.Unfriend(ctx, user.ID, rel.Owner)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", legal.Pick(r, "You are no longer friends.", "Ihr seid keine Freunde mehr."))

	return web.Back()
}
