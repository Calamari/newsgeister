// Package recommendations recommends a story to friends, to email addresses
// or on the person's public page, and answers the recommend dialog's
// questions.
package recommendations

import (
	"errors"
	"net/http"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/legal"
	"app/models"
	"app/services"
	"app/social"
)

// Create answers what the recommend dialog needs for a story: its title,
// the friends to pick from, and the plan's choice of audience. Item 0 is the
// dialog for a plain invite by email.
func Create(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	st := services.From(r).Store
	id, err := r.PathInt("item")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	visible, err := st.ItemVisible(r, user.ID, id)
	if err != nil {
		return web.Fail(err)
	}
	// The story may be visible through someone's recommendation.
	if !social.AllowOwn(r, policy.OwnSocial(policy.Relation{Viewer: user.ID, Owner: user.ID})) || !social.Allow(r, visible) {
		return web.Abort(http.StatusNotFound)
	}
	titles, err := st.ItemTitles(r, []int64{id})
	if err != nil {
		return web.Fail(err)
	}
	friends, err := st.FriendHandles(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}

	entitled := user.Entitlements(r)
	// Someone back on the free plan after paying is told again that new
	// recommendations are public.
	wasPaid := false
	if !entitled.RecipientsOnly {
		if wasPaid, err = st.WasPaid(r, user.ID); err != nil {
			return web.Fail(err)
		}
	}

	return web.JSON(map[string]any{
		"title":         titles[id],
		"friends":       friends,
		"paid":          entitled.RecipientsOnly,
		"wasPaid":       wasPaid,
		"defaultPublic": !user.StreamSettings().RecommendPrivate,
		"maxEmails":     domain.MaxEmailRecipients,
		"maxNote":       domain.NoteMaxLength,
	})
}

type answer struct {
	ID      int64  `json:"id"`
	Public  bool   `json:"public"`
	Message string `json:"message"`
}

type Recommend struct {
	ItemID  int64    `json:"itemId"`
	Friends []string `json:"friends"`
	Emails  []string `json:"emails"`
	Note    string   `json:"note"`
	Public  bool     `json:"public"`
}

func (f *Recommend) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ItemID, rule.Min(0)),
		rule.Field(&f.Friends, rule.Max(1000), rule.Each(rule.Max(40))),
		rule.Field(&f.Emails, rule.Max(domain.MaxEmailRecipients).Message("Send it to at most :max email addresses."),
			rule.Each(rule.Max(255))),
		// Counted again in runes after cleaning; this only caps the input.
		rule.Field(&f.Note, rule.Max(4*domain.NoteMaxLength)),
	)
}

// Store recommends the story. The answer says whether it is public, and
// for email addresses only that they were "sent", whatever became of them
// (architecture §8.4).
func Store(r *web.Request) *web.Response {
	form, err := social.Input[Recommend](r)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	done, err := social.Recommend(r, user, social.Recommendation{
		ItemID: form.ItemID, Friends: form.Friends, Emails: form.Emails, Note: form.Note, Public: form.Public,
	})
	switch {
	case errors.Is(err, social.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case err != nil:
		return web.Fail(err)
	}

	message := legal.Pick(r, "Recommended.", "Empfohlen.")
	switch {
	case form.ItemID == 0:
		message = legal.Pick(r, "Invite sent.", "Einladung gesendet.")
	case done.Public:
		message = legal.Pick(r, "Recommended. It's on your public page.", "Empfohlen. Es steht auf deiner öffentlichen Seite.")
	}
	if !r.ExpectsJSON() {
		inertia.Flash(r, "toast", message)

		return web.Back()
	}

	// A struct, not a map: the answer must be the same bytes whatever
	// became of the addresses.
	return web.JSON(answer{ID: done.ID, Public: done.Public, Message: message})
}
