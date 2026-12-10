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
