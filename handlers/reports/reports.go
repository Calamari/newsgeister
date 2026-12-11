// Package reports takes reports of notes and comments, from people signed
// in or out, for /admin/reports. Who reported stays with the report; the
// admin list doesn't show it.
package reports

import (
	"errors"
	"fmt"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/models"
	"app/services"
	"app/social"
)

// Reasons are the reasons a report may give.
var Reasons = []string{"spam", "harassment", "illegal", "other"}

type Report struct {
	RecommendationID int64  `json:"recommendationId"`
	CommentID        int64  `json:"commentId"`
	Reason           string `json:"reason"`
	Details          string `json:"details"`
}

func (f *Report) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.RecommendationID, rule.Required, rule.Min(1)),
		rule.Field(&f.CommentID, rule.Min(0)),
		rule.Field(&f.Reason, rule.Required, rule.In(Reasons...)),
		rule.Field(&f.Details, rule.Max(500)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := social.Input[Report](r)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	var viewer int64
	key := "reports:ip:" + r.IP()
	if user != nil {
		viewer = user.ID
		key = fmt.Sprintf("reports:user:%d", user.ID)
	}
	st := services.From(r).Store

	row, found, err := st.Recommendation(r, viewer, form.RecommendationID)
	if err != nil {
		return web.Fail(err)
	}
	var commentID *int64
	allowed := found
	if form.CommentID == 0 {
		// As the public page shows it: across a block, as signed out.
		allowed = allowed && row.Note != "" && policy.ReportNote(policy.PublicView(row.Relation), row.Policy())
	} else {
		comment, ok, err := st.Comment(r, form.CommentID)
		if err != nil {
			return web.Fail(err)
		}
		allowed = allowed && ok && comment.RecommendationID == row.ID && comment.AuthorID != viewer &&
			policy.ReportComment(row.Relation, row.Policy())
		commentID = &comment.ID
	}
	if !social.Allow(r, allowed) {
		return web.Abort(http.StatusNotFound)
	}

	_, err = rate.Attempt(r, key, rate.PerMinute(5), rate.PerDay(50))
	if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return web.Fail(tooMany.On("reason", "You sent a lot of reports. Try again in :seconds seconds."))
	} else if err != nil {
		return web.Fail(err)
	}

	reason := form.Reason
	if details, _ := domain.CleanUserText(form.Details, 500); details != "" {
		reason += ": " + details
	}
	if _, err := st.CreateReport(r, viewer, row.ID, commentID, reason); err != nil {
		return web.Fail(err)
	}
	if r.ExpectsJSON() {
		return web.NoContent()
	}
	inertia.Flash(r, "toast", "Thanks. We'll look at it.")

	return web.Back()
}
