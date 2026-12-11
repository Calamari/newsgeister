package commands

import (
	"context"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"app/internal/domain"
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

// SetPlan puts an account on a plan. Billing comes later; until then this is
// how a person gets the paid plan. Recommendations made earlier keep their
// audience: going back to free doesn't make recipients-only ones public.
type SetPlan struct{}

func (*SetPlan) Name() string        { return "users:plan" }
func (*SetPlan) Description() string { return "Put an account on the free or the paid plan" }

func (*SetPlan) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "handle", Description: "The handle of the account, with or without @", Required: true},
		{Name: "plan", Description: "free or paid", Required: true},
	}
}

func (*SetPlan) Run(ctx context.Context, c *console.Console) error {
	handle := domain.NormalizeHandle(c.Args[0])
	plan, ok := domain.ParsePlan(c.Args[1])
	if !ok {
		return fmt.Errorf("unknown plan %q: use free or paid", c.Args[1])
	}
	n, err := db.Table("users").WhereEq("handle", handle).Update(ctx, db.Values{"plan": string(plan)})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no account has the handle @%s", handle)
	}
	c.Successf("@%s is on the %s plan now.", handle, plan)

	return nil
}
