// Package handles answers whether a handle can be taken, for the live check
// while someone types one.
package handles

import (
	"errors"

	"go.laravel.com/web"

	"app/accounts"
	"app/internal/domain"
	"app/legal"
	"app/models"
)

type availability struct {
	Handle    string `json:"handle"`
	Available bool   `json:"available"`
	Message   string `json:"message"`
}

func Show(r *web.Request) *web.Response {
	handle := domain.NormalizeHandle(r.PathValue("handle"))
	var userID int64
	if user := models.CurrentUser(r); user != nil {
		userID = user.ID
	}

	err := accounts.CheckHandle(r, handle, userID)
	switch {
	case err == nil:
		return web.JSON(availability{Handle: handle, Available: true, Message: legal.Pick(r, "@"+handle+" is free.", "@"+handle+" ist frei.")})
	case errors.Is(err, accounts.ErrHandleTaken), errors.Is(err, domain.ErrHandleLength),
		errors.Is(err, domain.ErrHandleChars), errors.Is(err, domain.ErrHandleReserved):
		return web.JSON(availability{Handle: handle, Message: legal.Translate(r, err.Error())})
	}

	return web.Fail(err)
}
