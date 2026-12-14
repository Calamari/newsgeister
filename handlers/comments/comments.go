// Package comments writes and deletes comments on recommendations. Who may
// read and write them is architecture §8.2's: friends and recipients, while
// they are friends.
package comments

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/services"
	"app/social"
)

type Write struct {
	Body string `json:"body"`
}

func (f *Write) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Body, rule.Required, rule.Max(4*domain.CommentMaxLength)))
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("recommendation")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := social.Input[Write](r)
	if err != nil {
		return web.Fail(err)
	}
	body, ok := domain.CleanUserText(form.Body, domain.CommentMaxLength)
	if !ok || body == "" {
		return web.Invalid("body", fmt.Sprintf("A comment has 1 to %d characters.", domain.CommentMaxLength))
	}

	user := models.CurrentUser(r)
	svc := services.From(r)
	row, found, err := svc.Store.Recommendation(r, user.ID, id)
	if err != nil {
		return web.Fail(err)
	}
	if !social.Allow(r, found && policy.WriteComment(row.Relation, row.Policy())) {
		return web.Abort(http.StatusNotFound)
	}

	_, err = rate.Attempt(r, fmt.Sprintf("comments:%d", user.ID), rate.PerMinute(svc.Social.CommentsPerMinute))
	if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return web.Fail(tooMany.On("body", "You wrote a lot of comments. Try again in :seconds seconds."))
	} else if err != nil {
		return web.Fail(err)
	}

	var commentID int64
	err = db.Transaction(r, func(ctx context.Context) error {
		err := social.UseLimit(ctx, user.ID, store.LimitComments, 1, svc.Social.CommentsPerDay, "body", "comments")
		if err != nil {
			return err
		}
		commentID, err = svc.Store.CreateComment(ctx, id, user.ID, body)
		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	if r.ExpectsJSON() {
		return web.JSON(map[string]any{"comment": social.Comment{
			ID: commentID, Who: user.Handle, Body: body, At: date.Now(r), CanDelete: true,
		}})
	}

	return web.Back()
}

// Destroy deletes a comment: the author may delete theirs, the recommender
// any on their recommendation.
func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("comment")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	user := models.CurrentUser(r)
	st := services.From(r).Store
	comment, found, err := st.Comment(r, id)
	if err != nil {
		return web.Fail(err)
	}
	var recommender int64
	if found {
		row, ok, err := st.Recommendation(r, user.ID, comment.RecommendationID)
		if err != nil {
			return web.Fail(err)
		}
		found = ok
		recommender = row.FromID
	}
	if !social.Allow(r, found && policy.DeleteComment(user.ID, comment.AuthorID, recommender)) {
		return web.Abort(http.StatusNotFound)
	}
	if err := st.DeleteComment(r, id); err != nil {
		return web.Fail(err)
	}
	if r.ExpectsJSON() {
		return web.NoContent()
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Comment deleted.", "Kommentar gelöscht."))

	return web.Back()
}
