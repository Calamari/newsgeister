package social

import (
	"context"
	"time"

	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/stream"
)

// Card is a recommendation as the Friends page and the public page show it,
// with only what the policy lets the viewer see.
type Card struct {
	ID          int64     `json:"id"`
	From        string    `json:"from"`
	Note        string    `json:"note"`
	NoteRemoved bool      `json:"noteRemoved"`
	Public      bool      `json:"public"`
	At          time.Time `json:"at"`
	Unread      bool      `json:"unread"`
	Mine        bool      `json:"mine"`
	// Story is the full tile (summary, signals, the viewer's save and
	// vote) for friends, recipients and the owner; Item the minimal public
	// face for everyone else. Exactly one is set.
	Story *stream.Story      `json:"story"`
	Item  *store.PublicStory `json:"item"`
	// Comments is nil when the viewer may not read them.
	Comments   []Comment `json:"comments,omitzero"`
	CanComment bool      `json:"canComment"`
	CanReport  bool      `json:"canReport"`
}

// Comment is a comment as the viewer sees it.
type Comment struct {
	ID        int64     `json:"id"`
	Who       string    `json:"who"`
	Body      string    `json:"body"`
	Removed   bool      `json:"removed"`
	At        time.Time `json:"at"`
	CanDelete bool      `json:"canDelete"`
	CanReport bool      `json:"canReport"`
}

// List says which list the cards are for, which decides the policy rule a
// row must pass besides being visible.
type List int

const (
	ListPage List = iota
	ListInbox
	ListFeed
)

// Cards turns rows into cards for the viewer (nil signed out). Every row
// and comment goes through the policy; rows the policy refuses are left out
// (the queries already leave them out, so this is a second line).
func Cards(ctx context.Context, viewer *models.User, rows []store.RecommendationRow, list List) ([]Card, error) {
	st := services.From(ctx).Store
	var viewerID int64
	if viewer != nil {
		viewerID = viewer.ID
	}

	var kept []store.RecommendationRow
	for _, row := range rows {
		row.Relation.Viewer = viewerID
		rec := row.Policy()
		ok := policy.SeeRecommendation(row.Relation, rec)
		switch list {
		case ListInbox:
			ok = ok && policy.InInbox(row.Relation, rec)
		case ListFeed:
			ok = ok && policy.InFriendsFeed(row.Relation, rec)
		}
		if Allow(ctx, ok) {
			kept = append(kept, row)
		}
	}

	var detailed []stream.Entry
	var minimal, commented []int64
	for _, row := range kept {
		if policy.SeeStoryDetails(row.Relation, row.Policy()) {
			detailed = append(detailed, stream.Entry{ID: row.ItemID})
		} else {
			minimal = append(minimal, row.ItemID)
		}
		if policy.ReadComments(row.Relation, row.Policy()) {
			commented = append(commented, row.ID)
		}
	}

	tiles := map[int64]stream.Story{}
	if len(detailed) > 0 {
		stories, err := stream.Stories(ctx, viewer, detailed)
		if err != nil {
			return nil, err
		}
		for _, s := range stories {
			tiles[s.ID] = s
		}
	}
	public, err := st.PublicStories(ctx, minimal)
	if err != nil {
		return nil, err
	}
	comments, err := st.Comments(ctx, viewerID, commented)
	if err != nil {
		return nil, err
	}

	cards := make([]Card, 0, len(kept))
	for _, row := range kept {
		rec := row.Policy()
		card := Card{
			ID:          row.ID,
			From:        row.FromHandle,
			Note:        row.Note,
			NoteRemoved: row.NoteHidden,
			Public:      row.Public,
			At:          row.CreatedAt,
			Unread:      list == ListInbox && row.Unread,
			Mine:        row.Relation.Self(),
			CanComment:  policy.WriteComment(row.Relation, rec),
			CanReport:   row.Note != "" && !row.NoteHidden && policy.ReportNote(row.Relation, rec),
		}
		if row.NoteHidden {
			card.Note = ""
		}
		if list == ListInbox {
			card.At = row.ArrivedAt
		}
		if tile, ok := tiles[row.ItemID]; ok {
			card.Story = &tile
		} else if item, ok := public[row.ItemID]; ok {
			card.Item = &item
		} else {
			continue
		}
		if policy.ReadComments(row.Relation, rec) {
			card.Comments = []Comment{}
			for _, c := range comments[row.ID] {
				if !policy.SeeCommentBy(c.Relation) {
					continue
				}
				comment := Comment{
					ID: c.ID, Who: c.Handle, Body: c.Body, Removed: c.Hidden, At: c.CreatedAt,
					CanDelete: policy.DeleteComment(viewerID, c.UserID, row.FromID),
					CanReport: !c.Hidden && c.UserID != viewerID && policy.ReportComment(row.Relation, rec),
				}
				if c.Hidden {
					comment.Body = ""
				}
				card.Comments = append(card.Comments, comment)
			}
		}
		cards = append(cards, card)
	}

	return cards, nil
}
