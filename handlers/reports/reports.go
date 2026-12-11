// Package reports takes reports (notices, Art. 16 DSA) from people signed
// in or out: of a note or a comment from the report dialog, or of any page
// on NewsGeister from the notice form (/reports/new). Who reported stays
// with the report; the admin list doesn't show it. The reporter gets a
// confirmation and, later, the decision (package moderation).
package reports

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/legal"
	"app/models"
	"app/moderation"
	"app/services"
	"app/social"
)

// Reasons are the reasons a report may give: illegal content (a notice
// under the law), or a breach of the terms.
var Reasons = []string{"illegal", "harassment", "spam", "other"}

// ExplanationLength is the most characters an explanation may have.
const ExplanationLength = 2000

type Report struct {
	RecommendationID int64  `json:"recommendationId"`
	CommentID        int64  `json:"commentId"`
	Reason           string `json:"reason"`
	// Details is the report dialog's explanation (optional there).
	Details     string `json:"details"`
	Explanation string `json:"explanation"`
	Location    string `json:"location"`
	Name        string `json:"name"`
	Email       string `json:"email" transform:"lowercase"`
	GoodFaith   bool   `json:"goodFaith"`
	// Notice is set by the notice form, which asks for everything Art. 16
	// (2) DSA lists.
	Notice bool `json:"notice"`
}

func (f *Report) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.RecommendationID, rule.When(!f.Notice, rule.Required), rule.Min(0)),
		rule.Field(&f.CommentID, rule.Min(0)),
		rule.Field(&f.Reason, rule.Required, rule.In(Reasons...)),
		rule.Field(&f.Details, rule.Max(500)),
		rule.Field(&f.Explanation,
			rule.When(f.Notice, rule.Required.Message("Explain why the content is illegal or breaks the terms."), rule.Min(10)),
			rule.Max(ExplanationLength)),
		rule.Field(&f.Location, rule.When(f.Notice, rule.Required.Message("Give the address of the page.")), rule.Max(2000)),
		rule.Field(&f.Name, rule.Max(200)),
		rule.Field(&f.Email, rule.When(f.Email != "", rule.Email), rule.Max(255)),
		rule.Field(&f.GoodFaith, rule.When(f.Notice,
			rule.Accepted.Message("Confirm that your report is accurate and complete to the best of your knowledge."))),
	)
}

// Create shows the notice form; the location comes from the link that
// opened it (the footer passes the page the person was on).
func Create(r *web.Request) *web.Response {
	q := r.URL.Query()
	location := q.Get("location")
	if !onSite(r, location) {
		location = ""
	}
	var recommendation, comment int64
	_, _ = fmt.Sscan(q.Get("recommendation"), &recommendation)
	_, _ = fmt.Sscan(q.Get("comment"), &comment)

	return inertia.Render("Reports/New", inertia.Props{
		"location":         location,
		"recommendationId": recommendation,
		"commentId":        comment,
		"signedIn":         models.CurrentUser(r) != nil,
	})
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

	location := strings.TrimSpace(form.Location)
	if location == "" {
		location = r.Header.Get("Referer")
	}
	if !onSite(r, location) {
		if form.Notice {
			social.AllowOwn(r, true)
			return web.Invalid("location", "Give the address of a page on NewsGeister.")
		}
		location = ""
	}

	var commentID *int64
	if form.RecommendationID != 0 {
		row, found, err := st.Recommendation(r, viewer, form.RecommendationID)
		if err != nil {
			return web.Fail(err)
		}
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
	} else {
		// A page only: nothing of anyone is read.
		social.AllowOwn(r, true)
	}

	_, err = rate.Attempt(r, key, rate.PerMinute(5), rate.PerDay(50))
	if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
		return web.Fail(tooMany.On("reason", "You sent a lot of reports. Try again in :seconds seconds."))
	} else if err != nil {
		return web.Fail(err)
	}

	explanation := form.Explanation
	if explanation == "" {
		explanation = form.Details
	}
	explanation, _ = domain.CleanUserText(explanation, ExplanationLength)
	name, _ := domain.CleanUserText(form.Name, 200)
	var sealed string
	if form.Email != "" && user == nil {
		if sealed, err = crypt.EncryptString(r, domain.NormalizeEmail(form.Email)); err != nil {
			return web.Fail(err)
		}
	}
	lang := legal.Lang(r)
	id, err := st.CreateReport(r, store.NewReport{
		ReporterID: viewer, RecommendationID: form.RecommendationID, CommentID: commentID, Reason: form.Reason,
		Location: location, Explanation: explanation, ReporterName: name, ReporterEmail: sealed,
		GoodFaith: form.GoodFaith, Lang: lang,
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := moderation.Received(r, id, lang); err != nil {
		return web.Fail(err)
	}
	if r.ExpectsJSON() {
		return web.NoContent()
	}
	inertia.Flash(r, "toast", legal.Pick(r, "Thanks. We received your report and will look at it.",
		"Danke. Wir haben deine Meldung erhalten und sehen sie uns an."))

	return web.Back()
}

// onSite reports whether location is an address on this app: on the host
// the request came to, or on APP_URL's.
func onSite(r *web.Request, location string) bool {
	if location == "" {
		return false
	}
	u, err := url.Parse(location)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	for _, root := range []string{urls.To(r, "/"), config.From(r).App.URL} {
		if base, err := url.Parse(root); err == nil && base.Host != "" && strings.EqualFold(u.Host, base.Host) {
			return true
		}
	}

	return false
}
