package domain

// Plan is a person's plan (architecture §2). Every feature that depends on
// it asks here, so plan contents can change without touching the features.
type Plan string

const (
	PlanFree Plan = "free"
	PlanPaid Plan = "paid"
)

// IsPaid reports whether the plan includes the paid features: choosing
// recipients-only recommendations and the combined friends' feed.
func (p Plan) IsPaid() bool {
	return p == PlanPaid
}

// ParsePlan returns the plan named name, and false for an unknown name.
func ParsePlan(name string) (Plan, bool) {
	switch Plan(name) {
	case PlanFree, PlanPaid:
		return Plan(name), true
	}

	return PlanFree, false
}
