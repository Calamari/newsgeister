// Package adminexpanderdrafts asks the assistant to write an expander's
// first script or to adapt one (ADR 0012). The request is queued; the
// answer arrives as a draft version, already tried on the sample pages.
package adminexpanderdrafts

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/internal/ingest"
	"app/internal/store"
	"app/jobs"
	"app/legal"
	"app/models"
	"app/services"
)

type Request struct {
	Kind        string  `json:"kind"`
	Instruction string  `json:"instruction"`
	Items       []int64 `json:"items"`
	Version     int64   `json:"version"`
}

func (f *Request) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Kind, rule.Required, rule.In("write", "adapt")),
		rule.Field(&f.Instruction, rule.Max(2000)),
		rule.Field(&f.Items, rule.Max(3)),
		rule.Field(&f.Version, rule.Min(int64(0))),
	)
}

func Store(r *web.Request) *web.Response {
	id, err := r.PathInt("expander")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[Request]()
	if err != nil {
		return web.Fail(err)
	}
	form.Items = slices.Compact(slices.Sorted(slices.Values(form.Items)))
	if len(form.Items) == 0 {
		return web.Invalid("items", "Pick a stored page.")
	}
	s := services.From(r)
	if s.ExpanderWriter == nil {
		return web.Invalid("instruction", "The assistant’s model is not configured.")
	}
	if _, err := s.Store.ExpanderSummary(r, id); errors.Is(err, ingest.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	} else if err != nil {
		return web.Fail(err)
	}
	admin := models.CurrentUser(r)
	if n, err := s.Store.ExpanderDraftsSince(r, admin.ID, date.Now(r).Add(-24*time.Hour)); err != nil {
		return web.Fail(err)
	} else if n >= s.Expanders.DraftsPerDay {
		return web.Invalid("instruction", "You asked the assistant for many drafts today. Try again tomorrow.")
	}
	if pending, err := s.Store.PendingExpanderDraft(r, id); err != nil {
		return web.Fail(err)
	} else if pending {
		return web.Invalid("instruction", "The assistant is still writing the last draft.")
	}
	draft := store.NewExpanderDraft{ExpanderID: id, Kind: form.Kind, Instruction: form.Instruction, ItemIDs: form.Items, By: admin.ID}
	if form.Kind == "adapt" {
		if form.Version == 0 {
			return web.Invalid("version", "Pick the version to adapt.")
		}
		if _, err := s.Store.ExpanderVersion(r, id, form.Version); errors.Is(err, ingest.ErrNotFound) {
			return web.Invalid("version", "Pick the version to adapt.")
		} else if err != nil {
			return web.Fail(err)
		}
		draft.BaseVersionID = &form.Version
	}
	for _, item := range form.Items {
		page, err := s.Store.DigestPage(r, item)
		if errors.Is(err, ingest.ErrNotFound) {
			return web.Invalid("items", "Pick a stored page.")
		}
		if err != nil {
			return web.Fail(err)
		}
		if page.TDMReserved {
			return web.Invalid("items", "This page reserves text and data mining, so it isn’t read.")
		}
	}

	var draftID int64
	err = db.Transaction(r, func(ctx context.Context) error {
		var err error
		if draftID, err = s.Store.CreateExpanderDraft(ctx, draft); err != nil {
			return err
		}
		return jobs.EnqueueExpanderDraft(ctx, draftID)
	})
	if errors.Is(err, store.ErrDraftPending) {
		return web.Invalid("instruction", "The assistant is still writing the last draft.")
	}
	if err != nil {
		return web.Fail(err)
	}
	slog.InfoContext(r, "An admin asked the expander assistant for a draft.", "admin", admin.Handle, "expander", id, "draft", draftID, "kind", form.Kind)
	inertia.Flash(r, "toast", legal.Pick(r, "The assistant is writing a draft. It shows here when it is ready.", "Der Assistent schreibt einen Entwurf. Er erscheint hier, sobald er fertig ist."))

	return web.Back()
}
