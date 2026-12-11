package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/console"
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

// SetPlan puts an account on a plan by hand: for people without a Stripe
// subscription (testing the paid features, a gift), and with --force over
// one. Billing derives the plan from the subscription on its next event, so
// a forced plan lasts until Stripe next reports on the subscription.
// Recommendations made earlier keep their audience: going back to free
// doesn't make recipients-only ones public.
type SetPlan struct {
	force bool
}

func (*SetPlan) Name() string        { return "users:plan" }
func (*SetPlan) Description() string { return "Put an account on the free or the paid plan" }

func (s *SetPlan) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&s.force, "force", false, "Change the plan even though the account has a Stripe subscription")
}

func (*SetPlan) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "handle", Description: "The handle of the account, with or without @", Required: true},
		{Name: "plan", Description: "free or paid", Required: true},
	}
}

func (s *SetPlan) Run(ctx context.Context, c *console.Console) error {
	handle := domain.NormalizeHandle(c.Args[0])
	plan, ok := domain.ParsePlan(c.Args[1])
	if !ok {
		return fmt.Errorf("unknown plan %q: use free or paid", c.Args[1])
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
	if live && !s.force {
		return fmt.Errorf("@%s has a Stripe subscription, which sets their plan; change it in Stripe, or pass --force (it lasts until Stripe next reports on the subscription)", handle)
	}
	if _, err := st.SetPlan(ctx, id, plan); err != nil {
		return err
	}
	if live {
		c.Warnf("@%s has a Stripe subscription: its next event sets the plan again.", handle)
	}
	c.Successf("@%s is on the %s plan now.", handle, plan)

	return nil
}
