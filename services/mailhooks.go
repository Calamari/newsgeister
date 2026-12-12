package services

import (
	"errors"
	"fmt"
	"slices"

	"go.laravel.com/config"

	"app/internal/mailhooks"
)

// mailHookSecrets names the variable holding each provider's webhook
// signing secret.
var mailHookSecrets = map[string]string{
	mailhooks.Resend: "MAIL_RESEND_WEBHOOK_SECRET",
	mailhooks.Eusend: "MAIL_EUSEND_WEBHOOK_SECRET",
}

// newMailHooks is the verifier of each provider whose signing secret is
// set; a provider without one has no webhook (its endpoint answers 404).
func newMailHooks(env *config.Env) map[string]*mailhooks.Verifier {
	hooks := map[string]*mailhooks.Verifier{}
	for provider, name := range mailHookSecrets {
		if secret := env.String(name, ""); secret != "" {
			if v, err := mailhooks.NewVerifier(provider, secret); err == nil {
				hooks[provider] = v
			}
		}
	}

	return hooks
}

// CheckMailHooks refuses a signing secret that can't be the provider's.
func CheckMailHooks(env *config.Env) error {
	var errs []error
	for provider, name := range mailHookSecrets {
		if secret := env.String(name, ""); secret != "" {
			if _, err := mailhooks.NewVerifier(provider, secret); err != nil {
				errs = append(errs, fmt.Errorf("config: %s: %w", name, err))
			}
		}
	}

	return errors.Join(errs...)
}

// MissingMailHooks names the webhook secrets of the mailers in use that
// aren't set: their bounces and complaints would go unheard. SES and SMTP
// have no webhook of ours (docs/how-to/mail.md).
func MissingMailHooks(env *config.Env, m config.Mail) []string {
	var missing []string
	for mailer := range mailersInUse(m) {
		if name, ok := mailHookSecrets[mailer]; ok && env.String(name, "") == "" {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)

	return missing
}

func mailersInUse(m config.Mail) map[string]bool {
	used := map[string]bool{m.Mailer: true}
	if m.Mailer == "failover" {
		order := m.Failover
		if len(order) == 0 {
			order = []string{"resend", "ses"}
		}
		for _, name := range order {
			used[name] = true
		}
	}

	return used
}
