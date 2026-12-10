package accounts

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/mail"
	"go.laravel.com/web"

	"app/models"
)

// MailQueue carries account mail, which someone is waiting for, ahead of the
// ingest jobs on the default queue.
const MailQueue = "mail"

// SendVerificationLink is auth.SendVerificationLink on the mail queue.
func SendVerificationLink(r *web.Request, user *models.User) error {
	return auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error {
		return mail.To(user).OnQueue(MailQueue).Queue(ctx, auth.VerificationEmail{URL: link})
	})
}

// SendResetLink is auth.SendResetLink on the mail queue.
func SendResetLink(r *web.Request, email string) error {
	return auth.SendResetLinkWith(r, email, func(ctx context.Context, user *models.User, link string) error {
		return mail.To(user).OnQueue(MailQueue).Queue(ctx, auth.ResetPasswordEmail{URL: link})
	})
}
