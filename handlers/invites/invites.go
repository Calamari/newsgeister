// Package invites shows the page an invite link opens. Signed out, it keeps
// the invite in the session for the sign-up or sign-in that follows;
// signed in, it offers to accept. Accepting is a POST
// (inviteacceptances), so a link or an image can't make friends.
package invites

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
	"app/social"
)

// State is what the page offers.
const (
	StateOpen = "open"
	StateUsed = "used"
	StateOwn  = "own"
)

func Show(r *web.Request) *web.Response {
	token := r.PathValue("token")
	st := services.From(r).Store
	invite, ok, err := st.OpenInvite(r, social.TokenHash(token))
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	var viewer int64
	if user != nil {
		viewer = user.ID
	}

	props := inertia.Props{"state": StateUsed, "token": token, "signedIn": user != nil}
	var rel policy.Relation
	if ok {
		rel, err = st.Relation(r, viewer, invite.InviterID)
		if err != nil {
			return web.Fail(err)
		}
	}
	switch {
	case ok && rel.Self():
		social.AllowOwn(r, policy.OwnSocial(rel))
		props["state"] = StateOwn
	case social.Allow(r, ok && policy.UseInvite(rel)):
		if err := openInvite(r, invite, user, props); err != nil {
			return web.Fail(err)
		}
	}

	return inertia.Render("Invites/Show", props).WithHeader("X-Robots-Tag", "noindex")
}

func openInvite(r *web.Request, invite store.Invite, user *models.User, props inertia.Props) error {
	st := services.From(r).Store
	inviter, err := st.UserHandle(r, invite.InviterID)
	if err != nil {
		return err
	}
	props["state"] = StateOpen
	props["inviter"] = inviter
	if invite.RecommendationID != nil {
		row, found, err := st.Recommendation(r, invite.InviterID, *invite.RecommendationID)
		if err != nil {
			return err
		}
		if found {
			stories, err := st.PublicStories(r, []int64{row.ItemID})
			if err != nil {
				return err
			}
			if story, ok := stories[row.ItemID]; ok {
				props["story"] = story
			}
			if !row.NoteHidden {
				props["note"] = row.Note
			}
		}
	}
	if user == nil {
		social.RememberInvite(r, r.PathValue("token"))
		mayRegister, err := social.MayRegister(r)
		if err != nil {
			return err
		}
		props["mayRegister"] = mayRegister
	}

	return nil
}
