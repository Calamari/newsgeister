package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/internal/domain"
	"app/services"
)

// MakeAdmin gives an account access to /admin, or takes it away with --revoke.
type MakeAdmin struct {
	revoke bool
}

func (*MakeAdmin) Name() string        { return "users:make-admin" }
func (*MakeAdmin) Description() string { return "Give an account access to /admin" }

func (m *MakeAdmin) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&m.revoke, "revoke", false, "Take admin access away instead")
}

func (*MakeAdmin) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The handle of the account, with or without @", Required: true}}
}

func (m *MakeAdmin) Run(ctx context.Context, c *console.Console) error {
	handle := domain.NormalizeHandle(c.Args[0])
	n, err := db.Table("users").WhereEq("handle", handle).Update(ctx, db.Values{"is_admin": !m.revoke})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no account has the handle @%s", handle)
	}

	if m.revoke {
		c.Successf("@%s is no longer an admin.", handle)
	} else {
		c.Successf("@%s is an admin now and can open /admin.", handle)
	}

	return nil
}

// SetPlan puts an account on the paid plan by hand (plan_override), for
// good or until a date: testing the paid features, a gift. While set it
// wins over Mollie; "free" takes it back, and the plan is then what the
// Mollie subscription gives (free without one). An account with a live
// Mollie subscription needs --force for a hand-set plan, since it pays
// already. Recommendations made earlier keep their audience: going back to
// free doesn't make recipients-only ones public.
type SetPlan struct {
	force bool
	until string
}

func (*SetPlan) Name() string { return "users:plan" }

// berlin is the business's time zone: a hand-set plan --until a day lasts
// through that day there.
var berlin = mustBerlin()

func mustBerlin() *time.Location {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}

	return loc
}
func (*SetPlan) Description() string {
	return "Put an account on the paid plan by hand, or take that back"
}

func (s *SetPlan) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&s.force, "force", false, "Set the paid plan by hand even though the account has a Mollie subscription")
	flags.StringVar(&s.until, "until", "", "With paid: the last day (YYYY-MM-DD) of the hand-set plan, which ends at that day's end in Berlin; it lasts until taken back otherwise")
}

func (*SetPlan) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "handle", Description: "The handle of the account, with or without @", Required: true},
		{Name: "plan", Description: "paid (set by hand) or free (take the hand-set plan back)", Required: true},
	}
}

func (s *SetPlan) Run(ctx context.Context, c *console.Console) error {
	handle := domain.NormalizeHandle(c.Args[0])
	plan, ok := domain.ParsePlan(c.Args[1])
	if !ok {
		return fmt.Errorf("unknown plan %q: use free or paid", c.Args[1])
	}
	var until *time.Time
	if s.until != "" {
		if plan != domain.PlanPaid {
			return errors.New("--until goes with paid")
		}
		day, err := time.ParseInLocation(time.DateOnly, s.until, berlin)
		if err != nil {
			return fmt.Errorf("--until %q is not a day like 2027-01-31", s.until)
		}
		// The plan lasts through that day in Berlin: it ends at midnight
		// after it.
		end := day.AddDate(0, 0, 1).UTC()
		if !end.After(date.Now(ctx)) {
			return fmt.Errorf("--until %s has passed", s.until)
		}
		until = &end
	}
	st := services.From(ctx).Store
	id, err := db.Table("users").WhereEq("handle", handle).Value[int64](ctx, "id")
	if _, missing := errors.AsType[*db.NotFoundError](err); missing {
		return fmt.Errorf("no account has the handle @%s", handle)
	}
	if err != nil {
		return err
	}
	live, err := st.HasLiveSubscription(ctx, id)
	if err != nil {
		return err
	}
	if plan == domain.PlanPaid && live && !s.force {
		return fmt.Errorf("@%s has a Mollie subscription and pays for the paid plan already; pass --force to set it by hand anyway (it then wins over Mollie until taken back)", handle)
	}
	now, err := st.SetPlanOverride(ctx, id, plan == domain.PlanPaid, until)
	if err != nil {
		return err
	}
	switch {
	case plan == domain.PlanPaid && live:
		c.Warnf("@%s has a Mollie subscription: they keep paying for it. Cancel it in Settings or the Mollie dashboard if the hand-set plan replaces it.", handle)
	case plan == domain.PlanFree && now == domain.PlanPaid:
		c.Warnf("@%s stays on the paid plan through their Mollie subscription and the period they paid for; cancel the subscription to end it at the period's end.", handle)
	}
	if until != nil {
		c.Successf("@%s is on the %s plan now, set by hand through %s (until its end in Berlin).", handle, now, s.until)
	} else if plan == domain.PlanPaid {
		c.Successf("@%s is on the %s plan now, set by hand until taken back (users:plan %s free).", handle, now, handle)
	} else {
		c.Successf("@%s is on the %s plan now.", handle, now)
	}

	return nil
}
