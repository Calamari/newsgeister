package stream

import (
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"
)

const visitKey = "stream.visit"

type visit struct {
	Start  time.Time `json:"start"`
	Active time.Time `json:"active"`
}

// Visit returns the start of the person's current visit to the stream and
// marks them active. A look at the first block after VisitGap without
// activity starts a new visit; "Show more" always continues the current one,
// so its blocks follow on from the ones already shown.
func Visit(r *web.Request, first bool) time.Time {
	now := date.Now(r)
	v, ok := r.Session().Value[visit](visitKey)
	if !ok || (first && now.Sub(v.Active) > VisitGap) {
		v.Start = now
	}
	v.Active = now
	r.Session().Put(visitKey, v)

	return v.Start
}

// Touch marks the person active in their current visit, if they have one.
func Touch(r *web.Request) {
	if v, ok := r.Session().Value[visit](visitKey); ok {
		v.Active = date.Now(r)
		r.Session().Put(visitKey, v)
	}
}
