package commands

import (
	"context"
	"log/slog"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"app/bounces"
)

// ForgetBounce forgets the hard bounce of an account's address, for an
// operator who knows it works again (docs/how-to/mail.md): mail goes to it
// again, and a digest the bounce turned off comes back on.
type ForgetBounce struct{}

func (*ForgetBounce) Name() string { return "bounces:forget" }
func (*ForgetBounce) Description() string {
	return "Send email to an account's address again after a hard bounce"
}

func (*ForgetBounce) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "handle", Description: "The handle of the account, with or without @", Required: true}}
}

func (*ForgetBounce) Run(ctx context.Context, c *console.Console) error {
	user, err := userByHandle(ctx, c.Args[0])
	if err != nil {
		return err
	}
	forgot, err := bounces.Forget(ctx, user.Email)
	if err != nil {
		return err
	}
	if !forgot {
		c.Infof("@%s's address has no hard bounce; nothing to do.", user.Handle)
		return nil
	}
	slog.InfoContext(ctx, "An operator cleared an address's hard bounce.", "handle", user.Handle, "by", "bounces:forget")
	c.Successf("Email goes to @%s's address again. If it bounces again, it stops again.", user.Handle)

	return nil
}
