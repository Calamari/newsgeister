package store

import (
	"context"
	"slices"
	"time"

	"app/internal/policy"
)

// CommentsPerRecommendation is how many of the latest comments a list shows
// under each recommendation.
const CommentsPerRecommendation = 50

// CommentRow is a comment with what the policy needs to decide whether the
// viewer sees it.
type CommentRow struct {
	ID               int64
	RecommendationID int64
	UserID           int64
	Handle           string
	Body             string
	Hidden           bool
	CreatedAt        time.Time
	// Relation is the viewer's to the commenter.
	Relation policy.Relation
}

// Comments are the latest comments on each recommendation, oldest first,
// without those of people hidden from the viewer by a block. Whether the
// viewer may read a recommendation's comments at all is the caller's
// question for the policy.
func (s *Store) Comments(ctx context.Context, viewer int64, recommendationIDs []int64) (map[int64][]CommentRow, error) {
	comments := map[int64][]CommentRow{}
	if len(recommendationIDs) == 0 {
		return comments, nil
	}
	rows, err := s.db(ctx).QueryContext(ctx, `
		select c.id, c.recommendation_id, c.user_id, u.handle::text, c.body, c.hidden_at is not null, c.created_at,
			`+hasBlocked("$1", "c.user_id")+`, `+hasBlocked("c.user_id", "$1")+`
		from unnest($2::bigint[]) as rec(id)
		cross join lateral (
			select * from comments c where c.recommendation_id = rec.id and not `+eitherBlocked("$1", "c.user_id")+`
			order by c.created_at desc, c.id desc limit $3
		) c
		join users u on u.id = c.user_id`, viewer, recommendationIDs, CommentsPerRecommendation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		c := CommentRow{Relation: policy.Relation{Viewer: viewer}}
		if err := rows.Scan(&c.ID, &c.RecommendationID, &c.UserID, &c.Handle, &c.Body, &c.Hidden, &c.CreatedAt,
			&c.Relation.Blocking, &c.Relation.BlockedBy); err != nil {
			return nil, err
		}
		c.Relation.Owner = c.UserID
		c.CreatedAt = c.CreatedAt.UTC()
		comments[c.RecommendationID] = append(comments[c.RecommendationID], c)
	}
	for id := range comments {
		slices.Reverse(comments[id])
	}

	return comments, rows.Err()
}

// CreateComment stores a comment and returns its id.
func (s *Store) CreateComment(ctx context.Context, recommendationID, userID int64, body string) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into comments (recommendation_id, user_id, body, created_at) values ($1, $2, $3, $4) returning id`,
		recommendationID, userID, body, s.now(ctx)).Scan(&id)

	return id, err
}

// CommentInfo is who wrote a comment and on which recommendation.
type CommentInfo struct {
	ID               int64
	RecommendationID int64
	AuthorID         int64
	Hidden           bool
}

// Comment reads who wrote a comment and where.
func (s *Store) Comment(ctx context.Context, id int64) (CommentInfo, bool, error) {
	var c CommentInfo
	err := s.db(ctx).QueryRowContext(ctx, `
		select id, recommendation_id, user_id, hidden_at is not null from comments where id = $1`, id).
		Scan(&c.ID, &c.RecommendationID, &c.AuthorID, &c.Hidden)
	if isNoRows(err) {
		return c, false, nil
	}

	return c, err == nil, err
}

// DeleteComment deletes a comment.
func (s *Store) DeleteComment(ctx context.Context, id int64) error {
	_, err := s.exec(ctx, `delete from comments where id = $1`, id)

	return err
}
