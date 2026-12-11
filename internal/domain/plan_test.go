package domain_test

import (
	"reflect"
	"testing"
	"time"

	"app/internal/domain"
)

// TestEntitlements lists everything each plan includes, so a change to a
// plan's contents shows up here as one visible diff.
func TestEntitlements(t *testing.T) {
	caps := domain.AgentCaps{Free: 20, Paid: 100}
	want := map[domain.Plan]domain.Entitlements{
		domain.PlanFree: {
			RecipientsOnly:      false,
			FriendsFeed:         false,
			Presentations:       []domain.Presentation{domain.PresentationMosaic},
			AgentMessagesPerDay: 20,
			Ads:                 false,
			MorningDigest:       true,
			MorningPDF:          false,
		},
		domain.PlanPaid: {
			RecipientsOnly:      true,
			FriendsFeed:         true,
			Presentations:       []domain.Presentation{domain.PresentationMosaic, domain.PresentationGrid, domain.PresentationList},
			AgentMessagesPerDay: 100,
			Ads:                 false,
			MorningDigest:       true,
			MorningPDF:          true,
		},
	}
	for _, plan := range domain.Plans {
		if got := plan.Entitlements(caps); !reflect.DeepEqual(got, want[plan]) {
			t.Errorf("%s:\n got %+v\nwant %+v", plan, got, want[plan])
		}
	}
	if len(want) != len(domain.Plans) {
		t.Errorf("the table lists %d plans, there are %d", len(want), len(domain.Plans))
	}
	if got := domain.Plan("gold").Entitlements(caps); !reflect.DeepEqual(got, want[domain.PlanFree]) {
		t.Errorf("an unknown plan gets the free plan's entitlements, got %+v", got)
	}
	if got := domain.PlanPaid.Entitlements(domain.AgentCaps{Free: 5, Paid: 7}).AgentMessagesPerDay; got != 7 {
		t.Errorf("the paid cap comes from the configuration, got %d", got)
	}
}

func TestPlans(t *testing.T) {
	if p, ok := domain.ParsePlan("paid"); !ok || p != domain.PlanPaid {
		t.Error("paid is a plan")
	}
	if p, ok := domain.ParsePlan("gold"); ok || p != domain.PlanFree {
		t.Error("an unknown plan is not a plan, and reads as free")
	}
}

func TestPresentationFallsBackToMosaicAndKeepsTheChoice(t *testing.T) {
	free := domain.PlanFree.Entitlements(domain.DefaultAgentCaps)
	paid := domain.PlanPaid.Entitlements(domain.DefaultAgentCaps)
	for _, p := range domain.Presentations {
		if got := paid.Presentation(p); got != p {
			t.Errorf("paid, chose %s: got %s", p, got)
		}
		if got := free.Presentation(p); got != domain.PresentationMosaic {
			t.Errorf("free, chose %s: got %s, want mosaic", p, got)
		}
	}
	s := domain.Settings{Presentation: domain.PresentationList}.Resolved()
	if s.Presentation != domain.PresentationList {
		t.Errorf("the chosen style is kept in the settings, got %s", s.Presentation)
	}
	if s := (domain.Settings{Presentation: "carousel"}).Resolved(); s.Presentation != domain.PresentationMosaic {
		t.Errorf("an unknown style reads as mosaic, got %s", s.Presentation)
	}
	if s := (domain.Settings{}).Resolved(); s.Presentation != domain.PresentationMosaic {
		t.Errorf("no choice reads as mosaic, got %s", s.Presentation)
	}
}

func TestThePlanIsWorkedOutFromTheDatesWhenRead(t *testing.T) {
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Second), now.Add(time.Second)
	for name, c := range map[string]struct {
		override            string
		overrideUntil, paid *time.Time
		want                domain.Plan
	}{
		"nothing":                        {want: domain.PlanFree},
		"paid through later":             {paid: &after, want: domain.PlanPaid},
		"paid through passed":            {paid: &before, want: domain.PlanFree},
		"paid through exactly now":       {paid: &now, want: domain.PlanFree},
		"set by hand for good":           {override: "paid", want: domain.PlanPaid},
		"set by hand until later":        {override: "paid", overrideUntil: &after, want: domain.PlanPaid},
		"set by hand until passed":       {override: "paid", overrideUntil: &before, want: domain.PlanFree},
		"hand-set ended, still paid for": {override: "paid", overrideUntil: &before, paid: &after, want: domain.PlanPaid},
	} {
		if got := domain.PlanAt(now, c.override, c.overrideUntil, c.paid); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
