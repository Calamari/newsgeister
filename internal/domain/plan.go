package domain

import (
	"slices"
	"time"
)

// Plan is a person's plan (architecture §2). What a plan includes is said
// in one place, Entitlements: features ask for an entitlement, never for
// the plan's name, so plan contents can change without touching features.
type Plan string

const (
	PlanFree Plan = "free"
	PlanPaid Plan = "paid"
)

// Plans are the plans, cheapest first.
var Plans = []Plan{PlanFree, PlanPaid}

// ParsePlan returns the plan named name, and false for an unknown name.
func ParsePlan(name string) (Plan, bool) {
	if slices.Contains(Plans, Plan(name)) {
		return Plan(name), true
	}

	return PlanFree, false
}

// PlanAt is a person's plan at now, worked out when it is read: paid while
// a plan set by hand (override "paid") hasn't reached its end, or while the
// payments pay for it (paidThrough, which includes the grace after a
// failed payment while a subscription runs), else free. It needs nothing
// but the stored dates, so the plan ends on time when the payment provider
// can't be asked or billing is switched off.
func PlanAt(now time.Time, override string, overrideUntil, paidThrough *time.Time) Plan {
	if override == string(PlanPaid) && (overrideUntil == nil || overrideUntil.After(now)) {
		return PlanPaid
	}
	if paidThrough != nil && paidThrough.After(now) {
		return PlanPaid
	}

	return PlanFree
}

// Presentation is how the stream lays out its stories. Every style shows
// the same stories in the same order, a block of seven at a time; only the
// layout differs.
type Presentation string

const (
	// PresentationMosaic is the design system's Mosaic: tiles of different
	// sizes, the best match largest.
	PresentationMosaic Presentation = "mosaic"
	// PresentationGrid is an even grid of tiles of one size.
	PresentationGrid Presentation = "grid"
	// PresentationList is a compact list, one story per row.
	PresentationList Presentation = "list"
)

// Presentations are the styles in the order Settings offers them.
var Presentations = []Presentation{PresentationMosaic, PresentationGrid, PresentationList}

// ParsePresentation returns the style named name, and false for an unknown
// name.
func ParsePresentation(name string) (Presentation, bool) {
	if slices.Contains(Presentations, Presentation(name)) {
		return Presentation(name), true
	}

	return PresentationMosaic, false
}

// AgentCaps are the agent's written messages a day per plan; they come from
// configuration (AGENT_DAILY_MESSAGES_FREE, AGENT_DAILY_MESSAGES_PAID).
type AgentCaps struct {
	Free int
	Paid int
}

// DefaultAgentCaps are the caps without configuration.
var DefaultAgentCaps = AgentCaps{Free: 20, Paid: 100}

// Entitlements are what a plan includes.
type Entitlements struct {
	// RecipientsOnly lets a person send a recommendation only to the
	// people they pick; without it every recommendation is public.
	RecipientsOnly bool
	// FriendsFeed is the combined feed of all friends' recommendations.
	FriendsFeed bool
	// Presentations are the stream styles the person may use.
	Presentations []Presentation
	// AgentMessagesPerDay caps the written messages to the agent a day.
	AgentMessagesPerDay int
	// Ads: whether the person sees ads (no plan shows any yet).
	Ads bool
	// MorningDigest is the morning email with the person's top stories,
	// which they turn on in Settings.
	MorningDigest bool
	// MorningPDF is the Morning PDF, which comes later.
	MorningPDF bool
}

// Entitlements returns what the plan includes; caps are the configured
// agent limits. An unknown plan gets the free plan's.
func (p Plan) Entitlements(caps AgentCaps) Entitlements {
	if p == PlanPaid {
		return Entitlements{
			RecipientsOnly:      true,
			FriendsFeed:         true,
			Presentations:       []Presentation{PresentationMosaic, PresentationGrid, PresentationList},
			AgentMessagesPerDay: caps.Paid,
			Ads:                 false,
			MorningDigest:       true,
			MorningPDF:          true,
		}
	}

	return Entitlements{
		Presentations:       []Presentation{PresentationMosaic},
		AgentMessagesPerDay: caps.Free,
		// Ads come later; until then no plan shows any.
		Ads:           false,
		MorningDigest: true,
	}
}

// AllowsPresentation reports whether the person may use the style.
func (e Entitlements) AllowsPresentation(p Presentation) bool {
	return slices.Contains(e.Presentations, p)
}

// Presentation is the style the stream uses for someone who chose chosen:
// that style when the plan includes it, else Mosaic. The choice itself is
// kept, so it comes back after an upgrade.
func (e Entitlements) Presentation(chosen Presentation) Presentation {
	if e.AllowsPresentation(chosen) {
		return chosen
	}

	return PresentationMosaic
}
