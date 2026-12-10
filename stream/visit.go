package stream

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"
)

const visitKey = "stream.visit"

// visit is a person's current look at the stream; Shown are the clusters
// served in it, in order.
type visit struct {
	Start  time.Time `json:"start"`
	Active time.Time `json:"active"`
	Shown  []int64   `json:"shown,omitempty"`
}

// currentVisit returns the person's current visit to the stream and marks
// them active; the caller saves it. A look at the first block after
// VisitGap without activity starts a new visit; "Show more" always
// continues the current one, so its blocks follow on from the ones already
// shown.
func currentVisit(r *web.Request, first bool) visit {
	now := date.Now(r)
	v, ok := r.Session().Value[visit](visitKey)
	if !ok || (first && now.Sub(v.Active) > VisitGap) {
		v = visit{Start: now}
	}
	v.Active = now

	return v
}

// Touch marks the person active in their current visit, if they have one.
func Touch(r *web.Request) {
	if v, ok := r.Session().Value[visit](visitKey); ok {
		v.Active = date.Now(r)
		r.Session().Put(visitKey, v)
	}
}
