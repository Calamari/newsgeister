package accounts

import (
	"context"

	zxcvbn "github.com/nbutton23/zxcvbn-go"
	"go.laravel.com/validation"
)

// PasswordMessage is the error of a new password that is easy to guess.
const PasswordMessage = "This password is too easy to guess. Try a longer one, or a few unrelated words."

// PasswordRule refuses new passwords an attacker would guess early: common
// ones, keyboard runs, repeats and dates. zxcvbn estimates the guesses; we
// have no list of our own, and the framework's rule only counts character
// kinds. Scores 0 and 1 (under a million guesses) fail.
var PasswordRule validation.Rule = passwordRule{}

type passwordRule struct{}

func (passwordRule) Validate(_ context.Context, field validation.Field) error {
	password := field.String()
	// Shorter ones already fail the length rule; one message is enough.
	if len([]rune(password)) < 8 {
		return nil
	}
	if zxcvbn.PasswordStrength(password, nil).Score < 2 {
		return field.Fail(PasswordMessage)
	}

	return nil
}
